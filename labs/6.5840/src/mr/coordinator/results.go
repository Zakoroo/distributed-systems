package coordinator

import (
	"errors"
	"fmt"
	"os"

	"6.5840/mr"
	"6.5840/mr/internal/transport"
)

// Submit accepts the first current attempt, including results retried after restart.
func (c *Coordinator) Submit(args *mr.SubmitArgs, reply *mr.SubmitReply) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.finishPending(); err != nil {
		return err
	}
	a := args.Attempt
	tasks := c.state.tasks(a.Kind)
	if a.TaskID < 0 || a.TaskID >= len(tasks) {
		return nil
	}
	t := tasks[a.TaskID]
	if t.Winner != nil {
		reply.Accepted = sameAttempt(*t.Winner, a)
		return nil
	}
	if !c.state.eligible(a) {
		return nil
	}
	if a.Kind == mr.Map {
		next := c.state.clone()
		next.Maps[a.TaskID] = task{Winner: &a}
		if err := c.commit(next); err != nil {
			return err
		}
	} else if err := c.publishReduce(a, t.Active); err != nil {
		return err
	}
	for _, previous := range t.Active {
		delete(c.progress, previous.Token)
	}
	reply.Accepted = true
	c.showProgress()
	return nil
}

// publishReduce records the intended winner before moving its output. This
// lets restart recovery finish publication on either side of the rename.
func (c *Coordinator) publishReduce(a mr.Attempt, attempts []mr.Attempt) error {
	if err := requireRegularFile(c.stagedUploadPath(a)); err != nil {
		return fmt.Errorf("staged reduce output: %w", err)
	}
	next := c.state.clone()
	next.Pending = &a
	if err := c.commit(next); err != nil {
		return err
	}
	if err := c.finishPending(); err != nil {
		return err
	}

	p := c.progress[a.Token]
	if p.CompletedIncrements == p.TotalIncrements && p.TotalIncrements > 0 && p.Elapsed > 0 {
		c.reduceRates = append(c.reduceRates, float64(p.CompletedIncrements)/p.Elapsed.Seconds())
	}
	for _, other := range attempts {
		if other.Token == a.Token {
			continue
		}
		if err := os.Remove(c.stagedUploadPath(other)); err != nil && !os.IsNotExist(err) {
			c.logf("remove superseded upload: %v", err)
		}
	}
	return nil
}

// finishPending replays a reduce publication after a process crash.
// Callers either hold mu or are still opening the coordinator.
func (c *Coordinator) finishPending() error {
	a := c.state.Pending
	if a == nil {
		return nil
	}
	if err := os.Rename(c.stagedUploadPath(*a), c.finalOutputPath(a.TaskID)); err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		if err := requireRegularFile(c.finalOutputPath(a.TaskID)); err != nil {
			return fmt.Errorf("recover pending reduce %d: %w", a.TaskID, err)
		}
	}
	next := c.state.clone()
	next.Reduces[a.TaskID] = task{Winner: a}
	next.Pending = nil
	return c.commit(next)
}

// Missing confirms a failed partition fetch and invalidates only that map generation.
func (c *Coordinator) Missing(args *mr.MissingArgs, reply *mr.MissingReply) error {
	if args.Attempt.Kind != mr.Reduce || args.MapID < 0 || transport.ValidateEndpoint(args.Source.Worker) != nil || !transport.ValidToken(args.Source.Token) {
		return errors.New("invalid missing-partition report")
	}
	c.mu.Lock()
	if args.MapID >= len(c.state.Maps) || !c.state.eligible(args.Attempt) {
		c.mu.Unlock()
		reply.Released = true
		return nil
	}
	c.mu.Unlock()
	available := transport.PartitionAvailable(args.Source, args.Attempt.TaskID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.finishPending(); err != nil {
		return err
	}
	if !c.state.eligible(args.Attempt) {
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
	reduce := &next.Reduces[args.Attempt.TaskID]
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
		c.logf("map task %d partition %d unavailable at %s, scheduling recovery", args.MapID, args.Attempt.TaskID, args.Source.Worker)
	}
	reply.Released = true
	c.showProgress()
	return nil
}
