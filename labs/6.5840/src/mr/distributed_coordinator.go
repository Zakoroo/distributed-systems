package mr

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"net/rpc"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"6.5840/observability"
)

// distributedCoordinator owns the durable task ledger and the final output files.
type distributedCoordinator struct {
	mu          sync.Mutex
	dir         string
	state       checkpoint
	speculate   bool
	progress    map[string]ProgressArgs
	reduceRates []float64
	reporter    *observability.Reporter
}

// openDistributedCoordinator starts a new job or resumes the checkpoint in dir.
func openDistributedCoordinator(dir string, inputs []string, nReduce int, speculate bool, reporter *observability.Reporter) (*distributedCoordinator, error) {
	if dir == "" {
		return nil, errors.New("job directory is required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	c := &distributedCoordinator{dir: dir, speculate: speculate, reporter: reporter, progress: make(map[string]ProgressArgs)}
	data, err := ioutil.ReadFile(c.checkpointPath())
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &c.state); err != nil {
			return nil, fmt.Errorf("decode checkpoint: %w", err)
		}
		if err := c.state.validate(); err != nil {
			return nil, err
		}
		c.state.resetDeadlines()
		if err := c.finishPending(); err != nil {
			return nil, err
		}
		for id, t := range c.state.Reduces {
			if t.Winner != nil {
				if err := checkFile(c.output(id)); err != nil {
					return nil, fmt.Errorf("verify published reduce %d: %w", id, err)
				}
			}
		}
		c.logf("resumed job %s with fresh deadlines for active attempts", c.state.JobID)
	case os.IsNotExist(err):
		if len(inputs) == 0 || nReduce <= 0 {
			return nil, errors.New("a new job needs inputs and a positive reduce count")
		}
		for id, input := range inputs {
			if err := checkFile(input); err != nil {
				return nil, fmt.Errorf("verify input %d: %w", id, err)
			}
		}
		for id := 0; id < nReduce; id++ {
			if _, err := os.Lstat(c.output(id)); !os.IsNotExist(err) {
				return nil, fmt.Errorf("new job directory already contains or cannot check %s", c.output(id))
			}
		}
		jobID, err := token()
		if err != nil {
			return nil, err
		}
		state := checkpoint{Version: schemaVersion, JobID: jobID, Inputs: append([]string(nil), inputs...), Maps: make([]task, len(inputs)), Reduces: make([]task, nReduce)}
		if err := c.commit(state); err != nil {
			return nil, err
		}
		c.logf("started job %s with %d maps and %d reduces", jobID, len(inputs), nReduce)
	default:
		return nil, err
	}
	c.showProgress()
	return c, nil
}

// Handler serves scheduling RPCs, input downloads, and staged reduce uploads.
func (c *distributedCoordinator) Handler() (http.Handler, error) {
	server := rpc.NewServer()
	if err := server.RegisterName("Coordinator", c); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle(rpc.DefaultRPCPath, server)
	mux.HandleFunc("/input", c.serveInput)
	mux.HandleFunc("/output", c.receiveOutput)
	return mux, nil
}

// Fetch assigns ordinary work first, then optionally a single speculative copy.
func (c *distributedCoordinator) Fetch(args *FetchArgs, reply *DistributedAssignment) error {
	if err := checkWorker(args.Worker); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.finishPending(); err != nil {
		return err
	}
	if !validToken(args.RequestID) {
		return errors.New("invalid fetch request ID")
	}
	now := time.Now()
	for _, kind := range []string{Map, Reduce} {
		for _, t := range c.state.tasks(kind) {
			for _, a := range t.Active {
				if a.Worker == args.Worker && a.RequestID == args.RequestID && now.Before(a.Deadline) {
					// A reduce whose reply was lost may now need refreshed map inputs.
					if kind == Reduce && completed(c.state.Maps) != len(c.state.Maps) {
						continue
					}
					c.fillAssignment(a, reply)
					return nil
				}
			}
		}
	}
	kind := Map
	if completed(c.state.Maps) == len(c.state.Maps) {
		kind = Reduce
	}
	tasks := c.state.tasks(kind)
	reply.Action = Wait
	if kind == Reduce && completed(tasks) == len(tasks) {
		reply.Action = Exit
		return nil
	}

	for id, t := range tasks {
		if t.Winner == nil && !hasLiveAttempt(t, now) {
			return c.assign(kind, id, args, false, now, reply)
		}
	}
	if kind == Reduce && c.speculate {
		if id := c.speculationCandidate(args.Worker, now); id >= 0 {
			return c.assign(kind, id, args, true, now, reply)
		}
	}
	return nil
}

func hasLiveAttempt(t task, now time.Time) bool {
	for _, attempt := range t.Active {
		if now.Before(attempt.Deadline) {
			return true
		}
	}
	return false
}

func (c *distributedCoordinator) assign(kind string, id int, request *FetchArgs, speculative bool, now time.Time, reply *DistributedAssignment) error {
	key, err := token()
	if err != nil {
		return err
	}
	attempt := Attempt{Kind: kind, Task: id, Token: key, Worker: request.Worker, RequestID: request.RequestID, Deadline: now.Add(taskTimeout)}
	next := c.state.clone()
	t := &next.tasks(kind)[id]
	old := t.Active
	if !speculative {
		t.Active = nil
	}
	t.Active = append(t.Active, attempt)
	if err := c.commit(next); err != nil {
		return err
	}
	if !speculative && len(old) > 0 {
		for _, previous := range old {
			delete(c.progress, previous.Token)
		}
		c.logf("reassigned %s task %d after its deadline", kind, id)
	}
	if speculative {
		c.logf("assigned speculative copy of reduce task %d to %s", id, request.Worker)
	}
	c.fillAssignment(attempt, reply)
	return nil
}

func (c *distributedCoordinator) fillAssignment(attempt Attempt, reply *DistributedAssignment) {
	kind, id := attempt.Kind, attempt.Task
	*reply = DistributedAssignment{Action: kind, Attempt: attempt, NReduce: len(c.state.Reduces)}
	if kind == Map {
		reply.Name = c.state.Inputs[id]
	} else {
		reply.Inputs = make([]Location, len(c.state.Maps))
		for mapID, t := range c.state.Maps {
			reply.Inputs[mapID] = Location{Worker: t.Winner.Worker, Token: t.Winner.Token}
		}
	}
}

// Submit accepts the first current attempt, including results retried after restart.
func (c *distributedCoordinator) Submit(args *SubmitArgs, reply *SubmitReply) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.finishPending(); err != nil {
		return err
	}
	a := args.Attempt
	tasks := c.state.tasks(a.Kind)
	if a.Task < 0 || a.Task >= len(tasks) {
		return nil
	}
	t := tasks[a.Task]
	if t.Winner != nil {
		reply.Accepted = sameAttempt(*t.Winner, a)
		return nil
	}
	if !c.state.current(a) {
		return nil
	}
	next := c.state.clone()
	if a.Kind == Reduce {
		if err := checkFile(c.upload(a)); err != nil {
			return fmt.Errorf("staged reduce output: %w", err)
		}
		next.Pending = &a
		if err := c.commit(next); err != nil {
			return err
		}
		if err := c.finishPending(); err != nil {
			return err
		}
		if p := c.progress[a.Token]; p.Groups == p.Total && p.Total > 0 && p.Elapsed > 0 {
			c.reduceRates = append(c.reduceRates, float64(p.Groups)/p.Elapsed.Seconds())
		}
		for _, other := range t.Active {
			if other.Token != a.Token {
				if err := os.Remove(c.upload(other)); err != nil && !os.IsNotExist(err) {
					c.logf("remove superseded upload: %v", err)
				}
			}
		}
	} else {
		next.Maps[a.Task] = task{Winner: &a}
		if err := c.commit(next); err != nil {
			return err
		}
	}
	for _, previous := range t.Active {
		delete(c.progress, previous.Token)
	}
	reply.Accepted = true
	c.showProgress()
	return nil
}

// finishPending replays a reduce publication after a process crash.
// Callers either hold mu or are still opening the coordinator.
func (c *distributedCoordinator) finishPending() error {
	a := c.state.Pending
	if a == nil {
		return nil
	}
	if err := os.Rename(c.upload(*a), c.output(a.Task)); err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		if err := checkFile(c.output(a.Task)); err != nil {
			return fmt.Errorf("recover pending reduce %d: %w", a.Task, err)
		}
	}
	next := c.state.clone()
	next.Reduces[a.Task] = task{Winner: a}
	next.Pending = nil
	return c.commit(next)
}

type MissingReply struct{ Released bool }

// Missing confirms a failed partition fetch and invalidates only that map generation.
func (c *distributedCoordinator) Missing(args *MissingArgs, reply *MissingReply) error {
	if args.Attempt.Kind != Reduce || args.MapID < 0 || checkWorker(args.Source.Worker) != nil || !validToken(args.Source.Token) {
		return errors.New("invalid missing-partition report")
	}
	c.mu.Lock()
	if args.MapID >= len(c.state.Maps) || !c.state.current(args.Attempt) {
		c.mu.Unlock()
		reply.Released = true
		return nil
	}
	c.mu.Unlock()
	available := partitionAvailable(args.Source, args.Attempt.Task)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.finishPending(); err != nil {
		return err
	}
	if !c.state.current(args.Attempt) {
		reply.Released = true
		return nil
	}
	winner := c.state.Maps[args.MapID].Winner
	current := winner != nil && winner.Token == args.Source.Token && winner.Worker == args.Source.Worker
	if current && available {
		return nil
	}

	next := c.state.clone()
	if current {
		next.Maps[args.MapID] = task{}
	}
	reduce := &next.Reduces[args.Attempt.Task]
	for index, a := range reduce.Active {
		if sameAttempt(a, args.Attempt) {
			reduce.Active = append(reduce.Active[:index], reduce.Active[index+1:]...)
			break
		}
	}
	if err := c.commit(next); err != nil {
		return err
	}
	delete(c.progress, args.Attempt.Token)
	if current {
		c.logf("map task %d partition %d unavailable at %s, scheduling recovery", args.MapID, args.Attempt.Task, args.Source.Worker)
	}
	reply.Released = true
	c.showProgress()
	return nil
}

// Progress records a live attempt's latest reduction work sample.
func (c *distributedCoordinator) Progress(args *ProgressArgs, _ *struct{}) error {
	if args.Groups < 0 || args.Total < args.Groups || args.Elapsed < 0 {
		return errors.New("invalid progress")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.current(args.Attempt) && args.Elapsed >= c.progress[args.Attempt.Token].Elapsed {
		c.progress[args.Attempt.Token] = *args
	}
	return nil
}

func (c *distributedCoordinator) speculationCandidate(worker string, now time.Time) int {
	if len(c.reduceRates) < 2 {
		return -1
	}
	for _, t := range c.state.Reduces {
		if len(t.Active) > 1 {
			return -1
		}
	}
	rates := append([]float64(nil), c.reduceRates...)
	sort.Float64s(rates)
	typical := rates[len(rates)/2]
	best, longest := -1, 0.0
	for id, t := range c.state.Reduces {
		if len(t.Active) != 1 {
			continue
		}
		a := t.Active[0]
		if a.Worker == worker || !now.Before(a.Deadline) {
			continue
		}
		p := c.progress[a.Token]
		if p.Elapsed < time.Second || p.Groups == 0 || p.Groups == p.Total {
			continue
		}
		rate := float64(p.Groups) / p.Elapsed.Seconds()
		remaining := float64(p.Total-p.Groups) / rate
		backup := float64(p.Total)/typical + 1
		if rate < typical/2 && remaining > backup && remaining > longest {
			best, longest = id, remaining
		}
	}
	return best
}

func (c *distributedCoordinator) commit(next checkpoint) error {
	if err := writeCheckpoint(c.checkpointPath(), next); err != nil {
		return fmt.Errorf("checkpoint job: %w", err)
	}
	c.state = next
	return nil
}

func (c *distributedCoordinator) checkpointPath() string {
	return filepath.Join(c.dir, "checkpoint.json")
}
func (c *distributedCoordinator) output(id int) string {
	return filepath.Join(c.dir, fmt.Sprintf("mr-out-%d", id))
}
func (c *distributedCoordinator) upload(a Attempt) string {
	return filepath.Join(c.dir, ".upload-"+a.Token)
}

func (c *distributedCoordinator) logf(format string, args ...interface{}) {
	if c.reporter != nil {
		c.reporter.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

func (c *distributedCoordinator) showProgress() {
	maps, reduces := completed(c.state.Maps), completed(c.state.Reduces)
	if c.reporter != nil {
		c.reporter.Progress(fmt.Sprintf("map %d/%d | reduce %d/%d", maps, len(c.state.Maps), reduces, len(c.state.Reduces)), maps+reduces, len(c.state.Maps)+len(c.state.Reduces))
	}
	if maps == len(c.state.Maps) && reduces == len(c.state.Reduces) {
		c.logf("job %s complete", c.state.JobID)
	}
}
