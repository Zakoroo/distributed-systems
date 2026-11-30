package mr

import "time"

const (
	Map    = "map"
	Reduce = "reduce"
	Wait   = "wait"
	Exit   = "exit"
)

// Attempt identifies one execution of a task. Kind and TaskID identify the task.
// Token distinguishes retries and speculative copies, and also names their files.
// Worker is the serving endpoint. RequestID lets Fetch return this same assignment
// if its reply was lost. Deadline is reset for active attempts on restart.
type Attempt struct {
	Kind      string
	TaskID    int
	Token     string
	Worker    string
	RequestID string
	Deadline  time.Time `json:"-"`
}

// Location points to an accepted map attempt on the worker that serves it.
// The reducer uses its own task ID to pick a partition within that attempt.
type Location struct {
	Worker string
	Token  string
}

// Assignment is the coordinator's reply to Fetch. A map gets an input name and
// the number of partitions to write. A reduce gets one Location per map task.
// Wait and Exit carry only an Action.
type Assignment struct {
	Action  string
	Attempt Attempt
	Name    string
	Inputs  []Location
	NReduce int
}

// FetchArgs carries the worker endpoint and a request ID reused if the reply is lost.
type FetchArgs struct{ Worker, RequestID string }

// SubmitArgs identifies the attempt whose output is ready.
type SubmitArgs struct{ Attempt Attempt }

// SubmitReply reports whether the attempt was accepted as the winner.
type SubmitReply struct{ Accepted bool }

// MissingArgs identifies a reducer and the exact map output it failed to fetch.
type MissingArgs struct {
	Attempt Attempt
	MapID   int
	Source  Location
}

// MissingReply tells the reducer whether to abandon its current attempt.
type MissingReply struct{ Released bool }

// ProgressArgs reports an attempt’s completed and total work increments.
// A reduce increment is one key group. Elapsed covers the reduction itself.
type ProgressArgs struct {
	Attempt             Attempt
	CompletedIncrements int
	TotalIncrements     int
	Elapsed             time.Duration
}

// KeyValue is one intermediate record emitted by a mapper and read by a reducer.
type KeyValue struct {
	Key   string
	Value string
}
