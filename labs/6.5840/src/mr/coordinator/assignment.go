package coordinator

import (
	"errors"
	"time"

	"6.5840/mr"
	"6.5840/mr/internal/scheduler"
	"6.5840/mr/internal/transport"
)

// Fetch assigns ordinary work first, then optionally a single speculative copy.
func (c *Coordinator) Fetch(args *mr.FetchArgs, reply *mr.Assignment) error {
	if err := transport.ValidateEndpoint(args.Worker); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.finishPending(); err != nil {
		return err
	}
	if !transport.ValidToken(args.RequestID) {
		return errors.New("invalid fetch request ID")
	}
	now := time.Now()
	if previous, ok := c.state.previousAssignment(*args, now); ok {
		c.fillAssignment(previous, reply)
		return nil
	}
	decision := scheduler.Next(now, args.Worker, scheduler.Snapshot{
		Maps: c.schedulingTasks(c.state.Maps), Reduces: c.schedulingTasks(c.state.Reduces),
		ReduceRates: c.reduceRates,
	})
	switch decision.Action {
	case mr.Map, mr.Reduce:
		return c.assign(decision.Action, decision.TaskID, args, decision.Speculative, now, reply)
	default:
		reply.Action = decision.Action
		return nil
	}
}

// schedulingTasks copies the task fields used by the scheduler. Fetch holds c.mu.
func (c *Coordinator) schedulingTasks(tasks []task) []scheduler.Task {
	snapshot := make([]scheduler.Task, len(tasks))
	for id, t := range tasks {
		snapshot[id].Completed = t.Winner != nil
		for _, a := range t.Active {
			p := c.progress[a.Token]
			snapshot[id].Attempts = append(snapshot[id].Attempts, scheduler.Attempt{
				Worker: a.Worker, Deadline: a.Deadline,
				Progress: scheduler.Progress{CompletedIncrements: p.CompletedIncrements, TotalIncrements: p.TotalIncrements, Elapsed: p.Elapsed},
			})
		}
	}
	return snapshot
}

// assign creates an attempt and commits it before returning it to the worker.
// An ordinary retry replaces expired attempts. A speculative copy keeps the original active.
// The caller holds c.mu.
func (c *Coordinator) assign(kind string, id int, request *mr.FetchArgs, speculative bool, now time.Time, reply *mr.Assignment) error {
	key, err := transport.NewToken()
	if err != nil {
		return err
	}
	attempt := mr.Attempt{Kind: kind, TaskID: id, Token: key, Worker: request.Worker, RequestID: request.RequestID, Deadline: now.Add(taskTimeout)}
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

// fillAssignment builds the RPC reply from committed state. A map gets one
// input name. A reduce gets one source per map, in map task order.
func (c *Coordinator) fillAssignment(attempt mr.Attempt, reply *mr.Assignment) {
	kind, id := attempt.Kind, attempt.TaskID
	*reply = mr.Assignment{Action: kind, Attempt: attempt, NReduce: len(c.state.Reduces)}
	if kind == mr.Map {
		reply.Name = c.state.Inputs[id]
	} else {
		reply.Inputs = make([]mr.Location, len(c.state.Maps))
		for mapID, t := range c.state.Maps {
			reply.Inputs[mapID] = mr.Location{Worker: t.Winner.Worker, Token: t.Winner.Token}
		}
	}
}

// previousAssignment looks up a retried Fetch without creating a second attempt.
func (s *checkpoint) previousAssignment(request mr.FetchArgs, now time.Time) (mr.Attempt, bool) {
	mapsReady := completed(s.Maps) == len(s.Maps)
	for _, kind := range []string{mr.Map, mr.Reduce} {
		// A reducer needs fresh map locations after a map becomes unavailable.
		if kind == mr.Reduce && !mapsReady {
			break
		}
		for _, t := range s.tasks(kind) {
			for _, a := range t.Active {
				if a.Worker == request.Worker && a.RequestID == request.RequestID && now.Before(a.Deadline) {
					return a, true
				}
			}
		}
	}
	return mr.Attempt{}, false
}
