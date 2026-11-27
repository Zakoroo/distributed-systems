package mr

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/rpc"
	"time"
)

const (
	Map    = "map"
	Reduce = "reduce"
	Wait   = "wait"
	Exit   = "exit"
)

// Attempt identifies one execution of a task across coordinator restarts.
type Attempt struct {
	Kind      string
	Task      int
	Token     string
	Worker    string
	RequestID string
	Deadline  time.Time `json:"-"`
}

// Location identifies an immutable set of partitions on a mapper.
type Location struct {
	Worker string
	Token  string
}

// DistributedAssignment carries either a map input or the exact partitions a reducer needs.
type DistributedAssignment struct {
	Action  string
	Attempt Attempt
	Name    string
	Inputs  []Location
	NReduce int
}

type FetchArgs struct{ Worker, RequestID string }
type SubmitArgs struct{ Attempt Attempt }
type SubmitReply struct{ Accepted bool }
type MissingArgs struct {
	Attempt Attempt
	MapID   int
	Source  Location
}
type ProgressArgs struct {
	Attempt       Attempt
	Groups, Total int
	Elapsed       time.Duration
}

// token creates an identifier for an attempt or a worker incarnation.
func token() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// validToken checks the format before an identifier is used in a local path.
func validToken(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 16
}

// callDistributed bounds TCP connect, HTTP upgrade, and the RPC by a single deadline.
func callDistributed(address, method string, args, reply interface{}) error {
	const timeout = 2 * time.Second
	conn, err := net.DialTimeout("tcp", address, timeout)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(timeout)); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.0\r\n\r\n", rpc.DefaultRPCPath); err != nil {
		return err
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("RPC upgrade: %s", response.Status)
	}
	client := rpc.NewClient(conn)
	defer client.Close()
	return client.Call("Coordinator."+method, args, reply)
}
