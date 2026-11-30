package coordinator

import (
	"errors"
	"fmt"
	"time"

	"6.5840/mr"
	"6.5840/mr/internal/transport"
)

const taskTimeout = 10 * time.Second

// task tracks executions for one map or reduce. Its index in the checkpoint's
// Maps or Reduces slice is its task ID. Active contains attempts allowed to
// submit. Accepting a Winner clears Active.
type task struct {
	Active []mr.Attempt
	Winner *mr.Attempt
}

// checkpoint is the job state stored on the coordinator's disk. Inputs[i] is
// the source for Maps[i]. A map winner locates its worker's partitions. A
// reduce winner records that the final output is published. Progress samples
// and assignment deadlines are kept in memory.
type checkpoint struct {
	JobID   string
	Inputs  []string
	Maps    []task
	Reduces []task
	// Pending identifies one reduce result staged for publication as mr-out-N.
	// Restart can finish that rename before accepting more work.
	Pending *mr.Attempt
}

// clone gives each transition a private assignment slice before it is committed.
func (s checkpoint) clone() checkpoint {
	s.Maps = cloneTasks(s.Maps)
	s.Reduces = cloneTasks(s.Reduces)
	return s
}

// cloneTasks copies the task list and each mutable active-attempt slice.
// Winner pointers refer to immutable accepted attempts.
func cloneTasks(tasks []task) []task {
	copyOfTasks := append([]task(nil), tasks...)
	for id := range copyOfTasks {
		copyOfTasks[id].Active = append([]mr.Attempt(nil), copyOfTasks[id].Active...)
	}
	return copyOfTasks
}

// validate checks state relationships before a restarted coordinator accepts work.
func (s *checkpoint) validate() error {
	if !transport.ValidToken(s.JobID) || len(s.Inputs) != len(s.Maps) || len(s.Reduces) == 0 {
		return errors.New("invalid checkpoint job configuration")
	}
	seen := make(map[string]bool)
	for _, kind := range []string{mr.Map, mr.Reduce} {
		tasks := s.tasks(kind)
		for id, task := range tasks {
			if len(task.Active) > 2 || (task.Winner != nil && len(task.Active) != 0) {
				return fmt.Errorf("invalid %s task %d state", kind, id)
			}
			attempts := task.Active
			if task.Winner != nil {
				attempts = []mr.Attempt{*task.Winner}
			}
			for _, attempt := range attempts {
				if attempt.Kind != kind || attempt.TaskID != id || !transport.ValidToken(attempt.Token) || seen[attempt.Token] || transport.ValidateEndpoint(attempt.Worker) != nil || !transport.ValidToken(attempt.RequestID) {
					return fmt.Errorf("invalid attempt for %s task %d", kind, id)
				}
				seen[attempt.Token] = true
			}
		}
	}
	for _, input := range s.Inputs {
		if input == "" {
			return errors.New("empty input filename")
		}
	}
	if s.Pending != nil && (s.Pending.Kind != mr.Reduce || !s.eligible(*s.Pending)) {
		return errors.New("pending publication does not match an active reduce")
	}
	return nil
}

// tasks selects the task list for an RPC action such as Map or Reduce.
func (s *checkpoint) tasks(kind string) []task {
	switch kind {
	case mr.Map:
		return s.Maps
	case mr.Reduce:
		return s.Reduces
	default:
		return nil
	}
}

// eligible reports whether the attempt is still on the task’s active list.
// An expired attempt can still submit until it is removed from that list.
func (s *checkpoint) eligible(attempt mr.Attempt) bool {
	tasks := s.tasks(attempt.Kind)
	if attempt.TaskID < 0 || attempt.TaskID >= len(tasks) {
		return false
	}
	for _, active := range tasks[attempt.TaskID].Active {
		if sameAttempt(active, attempt) {
			return true
		}
	}
	return false
}

// sameAttempt compares the fields that identify an execution across retries.
func sameAttempt(a, b mr.Attempt) bool {
	return a.Kind == b.Kind && a.TaskID == b.TaskID && a.Token == b.Token && a.Worker == b.Worker
}

// resetDeadlines gives every recovered assignment a fresh timeout window.
func (s *checkpoint) resetDeadlines() {
	deadline := time.Now().Add(taskTimeout)
	for _, tasks := range [][]task{s.Maps, s.Reduces} {
		for id := range tasks {
			for index := range tasks[id].Active {
				tasks[id].Active[index].Deadline = deadline
			}
		}
	}
}

// completed counts tasks with an accepted result.
func completed(tasks []task) int {
	count := 0
	for _, task := range tasks {
		if task.Winner != nil {
			count++
		}
	}
	return count
}
