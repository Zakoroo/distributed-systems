// Package worker runs map and reduce attempts and exchanges files with peers.
package worker

import (
	"context"
	"errors"
	"fmt"
	"io/ioutil"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"6.5840/mr"
	"6.5840/mr/internal/transport"
)

var errReleased = errors.New("assignment released")
var errSuperseded = errors.New("attempt superseded")

// WorkerConfig describes the worker's local storage and reachable endpoint.
type WorkerConfig struct {
	Listen           string
	Coordinator      string
	Advertise        string
	Directory        string
	ReduceGroupDelay time.Duration
}

// worker runs tasks and serves completed map files from its own directory.
type worker struct {
	client  coordinatorClient
	config  WorkerConfig
	mapf    func(string, string) []mr.KeyValue
	reducef func(string, []string) string
}

// RunWorker serves local partitions while repeatedly taking assignments.
// A lost coordinator connection is retried until the explicit Exit response.
func RunWorker(config WorkerConfig, mapf func(string, string) []mr.KeyValue, reducef func(string, []string) string) error {
	if transport.ValidateEndpoint(config.Coordinator) != nil || transport.ValidateEndpoint(config.Advertise) != nil || config.Directory == "" || config.ReduceGroupDelay < 0 {
		return errors.New("worker needs valid coordinator and advertised addresses, a directory, and a nonnegative delay")
	}
	if err := os.MkdirAll(config.Directory, 0700); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", config.Listen)
	if err != nil {
		return err
	}
	defer listener.Close()

	w := &worker{config: config, mapf: mapf, reducef: reducef}
	w.client.address = config.Coordinator
	mux := http.NewServeMux()
	mux.HandleFunc("/partition", w.servePartition)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second}
	defer server.Close()
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Printf("serve partitions: %v", err)
		}
	}()
	log.Printf("worker serving partitions at %s", config.Advertise)

	for {
		var assignment mr.Assignment
		key, err := transport.NewToken()
		if err != nil {
			return err
		}
		w.client.request("Fetch", &mr.FetchArgs{Worker: config.Advertise, RequestID: key}, &assignment)
		switch assignment.Action {
		case mr.Wait:
			time.Sleep(200 * time.Millisecond)
		case mr.Exit:
			log.Print("coordinator confirmed job complete")
			return nil
		case mr.Map, mr.Reduce:
			if err := w.execute(assignment); err != nil && err != errReleased && err != errSuperseded {
				log.Printf("%s task %d: %v", assignment.Action, assignment.Attempt.TaskID, err)
			}
		default:
			return fmt.Errorf("unknown assignment %q", assignment.Action)
		}
	}
}

// execute creates an attempt directory, starts progress reports, and submits the
// result after staging succeeds. A successful map has already moved its partitions
// to a stable local directory by the time the temporary directory is cleaned up.
func (w *worker) execute(a mr.Assignment) error {
	dir, err := ioutil.TempDir(w.config.Directory, ".attempt-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	report := &workProgress{attempt: a.Attempt}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go w.reportPeriodically(ctx, report)
	switch a.Action {
	case mr.Map:
		err = w.runMap(a, dir)
	case mr.Reduce:
		err = w.runReduce(a, dir, report)
	}
	if err != nil {
		return err
	}

	stop()
	var ignored struct{}
	_ = w.client.rpc("Progress", report.sample(), &ignored)
	var submitted mr.SubmitReply
	w.client.request("Submit", &mr.SubmitArgs{Attempt: a.Attempt}, &submitted)
	if !submitted.Accepted {
		if a.Action == mr.Map {
			os.RemoveAll(filepath.Join(w.config.Directory, "map-"+a.Attempt.Token))
		}
		return errSuperseded
	}
	return nil
}
