package scheduler

import (
	"testing"
	"time"

	"6.5840/mr"
)

// TestNextWaitsForMaps verifies the phase barrier and the exact retry boundary.
func TestNextWaitsForMaps(t *testing.T) {
	deadline := time.Unix(100, 0)
	job := Snapshot{
		Maps:    []Task{{Attempts: []Attempt{{Deadline: deadline}}}},
		Reduces: []Task{{}},
	}
	if got := Next(deadline.Add(-time.Nanosecond), "idle", job); got.Action != mr.Wait {
		t.Fatalf("expected to wait for the running map, got %+v", got)
	}
	if got := Next(deadline, "idle", job); got != (Decision{Action: mr.Map, TaskID: 0}) {
		t.Fatalf("expected to retry the map at its deadline, got %+v", got)
	}
	job.Maps[0] = Task{Completed: true}
	if got := Next(deadline, "idle", job); got != (Decision{Action: mr.Reduce, TaskID: 0}) {
		t.Fatalf("expected reduce after map completion, got %+v", got)
	}
	job.Reduces[0].Completed = true
	if got := Next(deadline, "idle", job); got.Action != mr.Exit {
		t.Fatalf("expected exit after reduce completion, got %+v", got)
	}
}

// TestNextSpeculatesOnReportedStall distinguishes zero progress from no sample.
func TestNextSpeculatesOnReportedStall(t *testing.T) {
	now := time.Unix(100, 0)
	job := Snapshot{
		Reduces:     []Task{{Attempts: []Attempt{{Worker: "busy", Deadline: now.Add(5 * time.Second)}}}},
		ReduceRates: []float64{40, 50},
	}
	if got := Next(now, "idle", job); got.Action != mr.Wait {
		t.Fatalf("expected to wait without a progress sample, got %+v", got)
	}
	attempt := &job.Reduces[0].Attempts[0]
	attempt.Progress = Progress{TotalIncrements: 100, Elapsed: 2 * time.Second}
	if got := Next(now, "idle", job); got.Action != mr.Wait {
		t.Fatalf("expected to wait before the estimated three-second backup time, got %+v", got)
	}
	attempt.Progress.Elapsed = 3 * time.Second
	if got := Next(now, "idle", job); got != (Decision{Action: mr.Reduce, TaskID: 0, Speculative: true}) {
		t.Fatalf("expected a speculative copy for the reported stall, got %+v", got)
	}
}
