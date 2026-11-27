package mr

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"time"
)

const schemaVersion = 1

type task struct {
	Active []Attempt
	Winner *Attempt
}

type checkpoint struct {
	Version int
	JobID   string
	Inputs  []string
	Maps    []task
	Reduces []task
	// Pending names a durable staged reduce upload whose publication can be replayed.
	Pending *Attempt
}

// clone gives each transition a private assignment slice before it is committed.
func (s checkpoint) clone() checkpoint {
	s.Maps = cloneTasks(s.Maps)
	s.Reduces = cloneTasks(s.Reduces)
	return s
}

func cloneTasks(tasks []task) []task {
	copyOfTasks := append([]task(nil), tasks...)
	for id := range copyOfTasks {
		copyOfTasks[id].Active = append([]Attempt(nil), copyOfTasks[id].Active...)
	}
	return copyOfTasks
}

// validate checks state relationships before a restarted coordinator accepts work.
func (s *checkpoint) validate() error {
	if s.Version != schemaVersion || !validToken(s.JobID) || len(s.Inputs) != len(s.Maps) || len(s.Reduces) == 0 {
		return errors.New("invalid checkpoint schema or job configuration")
	}
	seen := make(map[string]bool)
	for _, kind := range []string{Map, Reduce} {
		tasks := s.tasks(kind)
		for id, task := range tasks {
			if len(task.Active) > 2 || (task.Winner != nil && len(task.Active) != 0) {
				return fmt.Errorf("invalid %s task %d state", kind, id)
			}
			attempts := task.Active
			if task.Winner != nil {
				attempts = []Attempt{*task.Winner}
			}
			for _, attempt := range attempts {
				if attempt.Kind != kind || attempt.Task != id || !validToken(attempt.Token) || seen[attempt.Token] || checkWorker(attempt.Worker) != nil || !validToken(attempt.RequestID) {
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
	if s.Pending != nil && (s.Pending.Kind != Reduce || !s.current(*s.Pending)) {
		return errors.New("pending publication does not match an active reduce")
	}
	return nil
}

func (s *checkpoint) tasks(kind string) []task {
	switch kind {
	case Map:
		return s.Maps
	case Reduce:
		return s.Reduces
	default:
		return nil
	}
}

func (s *checkpoint) current(attempt Attempt) bool {
	tasks := s.tasks(attempt.Kind)
	if attempt.Task < 0 || attempt.Task >= len(tasks) {
		return false
	}
	for _, active := range tasks[attempt.Task].Active {
		if sameAttempt(active, attempt) {
			return true
		}
	}
	return false
}

func sameAttempt(a, b Attempt) bool {
	return a.Kind == b.Kind && a.Task == b.Task && a.Token == b.Token && a.Worker == b.Worker
}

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

// writeCheckpoint atomically replaces the checkpoint after syncing its contents.
func writeCheckpoint(path string, state checkpoint) error {
	file, err := ioutil.TempFile(filepath.Dir(path), ".checkpoint-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err = json.NewEncoder(file).Encode(state); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func completed(tasks []task) int {
	count := 0
	for _, task := range tasks {
		if task.Winner != nil {
			count++
		}
	}
	return count
}
