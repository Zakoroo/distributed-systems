// Package scheduler chooses the next task from a read-only job snapshot.
package scheduler

import (
	"sort"
	"time"

	"6.5840/mr"
)

// Attempt contains the deadline and progress the scheduling policy can observe.
type Attempt struct {
	Worker   string
	Deadline time.Time
	Progress Progress
}

// Progress reports completed and total increments of work for an attempt.
type Progress struct {
	CompletedIncrements int
	TotalIncrements     int
	Elapsed             time.Duration
}

// Task describes completion and attempts. Its position in the slice is its ID.
type Task struct {
	Completed bool
	Attempts  []Attempt
}

// Snapshot describes the work and the recent completed reduce rates.
type Snapshot struct {
	Maps, Reduces []Task
	ReduceRates   []float64
}

// Decision recommends an action without creating or modifying an assignment.
type Decision struct {
	Action      string
	TaskID      int
	Speculative bool
}

// Next prefers ordinary work and waits for all maps before offering reductions.
// A reduce can get one speculative copy when ordinary work is already assigned.
func Next(now time.Time, worker string, job Snapshot) Decision {
	action, tasks := mr.Reduce, job.Reduces
	for _, task := range job.Maps {
		if !task.Completed {
			action, tasks = mr.Map, job.Maps
			break
		}
	}

	unfinished := false
	for id, task := range tasks {
		if task.Completed {
			continue
		}
		unfinished = true
		if !hasLiveAttempt(task, now) {

			return Decision{Action: action, TaskID: id}
		}
	}

	if !unfinished {
		return Decision{Action: mr.Exit}
	}

	if action == mr.Reduce {
		if id, ok := speculationCandidate(now, worker, tasks, job.ReduceRates); ok {
			return Decision{Action: mr.Reduce, TaskID: id, Speculative: true}
		}
	}
	return Decision{Action: mr.Wait}
}

// hasLiveAttempt reports whether any attempt still has time on its lease.
func hasLiveAttempt(task Task, now time.Time) bool {
	for _, attempt := range task.Attempts {
		if now.Before(attempt.Deadline) {
			return true
		}
	}
	return false
}

// speculationCandidate chooses the slow reduce with the longest estimated
// remaining time, provided a fresh attempt is likely to finish sooner.
func speculationCandidate(now time.Time, worker string, tasks []Task, completedRates []float64) (int, bool) {
	// Use at least two completed samples as a baseline.
	if len(completedRates) < 2 {
		return 0, false
	}

	// Allow only one backup across the job.
	for _, task := range tasks {
		if len(task.Attempts) > 1 {
			return 0, false
		}
	}

	rates := append([]float64(nil), completedRates...)
	sort.Float64s(rates)
	typical := rates[len(rates)/2]
	best, longest := -1, 0.0
	for id, task := range tasks {

		if len(task.Attempts) != 1 {
			continue
		}

		// An expired attempt is handled by ordinary reassignment.
		attempt := task.Attempts[0]
		if attempt.Worker == worker || !now.Before(attempt.Deadline) {
			continue
		}

		p := attempt.Progress
		if p.Elapsed < time.Second || p.CompletedIncrements == p.TotalIncrements {
			continue
		}

		rate := float64(p.CompletedIncrements) / p.Elapsed.Seconds()
		if rate >= typical/2 {
			continue
		}
		backup := float64(p.TotalIncrements)/typical + 1
		if rate == 0 {
			// A reported stall takes priority once a fresh copy could have finished.
			if p.Elapsed.Seconds() >= backup {
				return id, true
			}
			continue
		}
		remaining := float64(p.TotalIncrements-p.CompletedIncrements) / rate
		if remaining > backup && remaining > longest {
			best, longest = id, remaining
		}
	}
	return best, best >= 0
}
