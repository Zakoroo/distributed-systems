// Package coordinator schedules tasks and records accepted results.
package coordinator

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/rpc"
	"os"
	"path/filepath"
	"sync"

	"6.5840/mr"
	checkpointfile "6.5840/mr/internal/checkpoint"
	"6.5840/mr/internal/transport"
	"6.5840/observability"
)

// Coordinator owns the durable task ledger and the final output files.
// Its mutex protects task transitions and the progress samples used to schedule them.
type Coordinator struct {
	mu          sync.Mutex
	dir         string
	state       checkpoint
	progress    map[string]mr.ProgressArgs
	reduceRates []float64
	reporter    *observability.Reporter
}

// openCoordinator starts a new job or resumes the checkpoint in dir.
func openCoordinator(
	dir string,
	inputs []string,
	nReduce int,
	reporter *observability.Reporter,
) (*Coordinator, error) {
	if dir == "" {
		return nil, errors.New("job directory is required")
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}

	// Create a new coordinator with the specfied job directory
	c := &Coordinator{
		dir:      dir,
		reporter: reporter,
		progress: make(map[string]mr.ProgressArgs),
	}

	// Load checkpoint if any exist (and not malformed) to recover from server crashes
	err := checkpointfile.Load(c.checkpointPath(), &c.state)
	switch {
	case err == nil:
		if err := c.state.validate(); err != nil {
			return nil, err
		}
		c.state.resetDeadlines()
		if err := c.finishPending(); err != nil {
			return nil, err
		}
		for id, t := range c.state.Reduces {
			if t.Winner != nil {
				if err := requireRegularFile(c.finalOutputPath(id)); err != nil {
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
			if err := requireRegularFile(input); err != nil {
				return nil, fmt.Errorf("verify input %d: %w", id, err)
			}
		}
		for id := 0; id < nReduce; id++ {
			if _, err := os.Lstat(c.finalOutputPath(id)); !os.IsNotExist(err) {
				return nil, fmt.Errorf("new job directory already contains or cannot check %s", c.finalOutputPath(id))
			}
		}
		jobID, err := transport.NewToken()
		if err != nil {
			return nil, err
		}
		state := checkpoint{JobID: jobID, Inputs: append([]string(nil), inputs...), Maps: make([]task, len(inputs)), Reduces: make([]task, nReduce)}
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
func (c *Coordinator) Handler() (http.Handler, error) {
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

// Progress records a live attempt's latest reduction work sample.
func (c *Coordinator) Progress(args *mr.ProgressArgs, _ *struct{}) error {
	if args.CompletedIncrements < 0 || args.TotalIncrements < args.CompletedIncrements || args.Elapsed < 0 {
		return errors.New("invalid progress")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.eligible(args.Attempt) && args.Elapsed >= c.progress[args.Attempt.Token].Elapsed {
		c.progress[args.Attempt.Token] = *args
	}
	return nil
}

// commit saves a proposed state before making it visible in memory.
// RPC handlers hold c.mu while committing. Startup commits before serving requests.
func (c *Coordinator) commit(next checkpoint) error {
	if err := checkpointfile.Save(c.checkpointPath(), next); err != nil {
		return fmt.Errorf("checkpoint job: %w", err)
	}
	c.state = next
	return nil
}

// checkpointPath returns the name of the saved job state.
func (c *Coordinator) checkpointPath() string {
	return filepath.Join(c.dir, "checkpoint.json")
}

// finalOutputPath returns the final mr-out-N path for a reduce task.
func (c *Coordinator) finalOutputPath(id int) string {
	return filepath.Join(c.dir, fmt.Sprintf("mr-out-%d", id))
}

// stagedUploadPath returns the staging path for one reduce attempt on the coordinator.
func (c *Coordinator) stagedUploadPath(a mr.Attempt) string {
	return filepath.Join(c.dir, ".upload-"+a.Token)
}

// logf keeps log lines readable alongside the progress bar, when enabled.
func (c *Coordinator) logf(format string, args ...interface{}) {
	if c.reporter != nil {
		c.reporter.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// showProgress counts accepted outputs. Running-attempt samples are used separately
// by the scheduler.
func (c *Coordinator) showProgress() {
	maps, reduces := completed(c.state.Maps), completed(c.state.Reduces)
	if c.reporter != nil {
		c.reporter.Progress(fmt.Sprintf("map %d/%d | reduce %d/%d", maps, len(c.state.Maps), reduces, len(c.state.Reduces)), maps+reduces, len(c.state.Maps)+len(c.state.Reduces))
	}
	if maps == len(c.state.Maps) && reduces == len(c.state.Reduces) {
		c.logf("job %s complete", c.state.JobID)
	}
}
