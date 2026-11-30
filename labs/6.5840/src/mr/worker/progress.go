package worker

import (
	"context"
	"sync"
	"time"

	"6.5840/mr"
)

// workProgress lets the task and its background reporter share a consistent sample.
type workProgress struct {
	mu                                   sync.Mutex
	attempt                              mr.Attempt
	completedIncrements, totalIncrements int
	start                                time.Time
	elapsed                              time.Duration
}

// begin starts measuring the reduce phase after its input has been sorted.
func (p *workProgress) begin(total int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.totalIncrements = total
	p.start = time.Now()
}

// advance records one group and freezes the duration when the last group finishes.
func (p *workProgress) advance() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.completedIncrements++
	if p.completedIncrements == p.totalIncrements {
		p.elapsed = time.Since(p.start)
	}
}

// sample returns a copy of the counters and the elapsed reduction time.
// Before reduction starts, elapsed time and increment counts are zero.
func (p *workProgress) sample() *mr.ProgressArgs {
	p.mu.Lock()
	defer p.mu.Unlock()
	sample := &mr.ProgressArgs{Attempt: p.attempt, CompletedIncrements: p.completedIncrements, TotalIncrements: p.totalIncrements}
	sample.Elapsed = p.elapsed
	if sample.Elapsed == 0 && !p.start.IsZero() {
		sample.Elapsed = time.Since(p.start)
	}
	return sample
}

// reportPeriodically sends best-effort samples until the attempt stops.
func (w *worker) reportPeriodically(ctx context.Context, p *workProgress) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var reply struct{}
			_ = w.client.rpc("Progress", p.sample(), &reply)
		}
	}
}
