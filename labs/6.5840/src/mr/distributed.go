package mr

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"6.5840/observability"
)

// distributedMode selects the TCP backend for the supplied lab commands.
func distributedMode() bool {
	switch mode := os.Getenv("MR_MODE"); mode {
	case "", "basic":
		return false
	case "distributed":
		return true
	default:
		log.Fatalf("invalid MR_MODE %q; expected basic or distributed", mode)
		return false
	}
}

// startDistributedCoordinator opens the checkpoint and serves workers on TCP.
func startDistributedCoordinator(files []string, nReduce int) error {
	if value := os.Getenv("MR_REDUCE"); value != "" {
		count, err := strconv.Atoi(value)
		if err != nil || count <= 0 {
			return fmt.Errorf("MR_REDUCE must be a positive integer")
		}
		nReduce = count
	}
	speculate := false
	if value := os.Getenv("MR_SPECULATE"); value != "" {
		var err error
		speculate, err = strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("invalid MR_SPECULATE: %w", err)
		}
	}
	listen := os.Getenv("MR_LISTEN")
	if listen == "" {
		listen = ":8080"
	}
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	c, err := openDistributedCoordinator(os.Getenv("MR_JOB_DIR"), files, nReduce, speculate, coordinatorReporter())
	if err != nil {
		listener.Close()
		return err
	}
	handler, err := c.Handler()
	if err != nil {
		listener.Close()
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			log.Fatalf("serve distributed coordinator: %v", err)
		}
	}()
	return nil
}

// startDistributedWorker serves worker-local partitions and runs assigned work.
func startDistributedWorker(mapf func(string, string) []KeyValue, reducef func(string, []string) string) error {
	var delay time.Duration
	if value := os.Getenv("MR_REDUCE_GROUP_DELAY"); value != "" {
		var err error
		delay, err = time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("invalid MR_REDUCE_GROUP_DELAY: %w", err)
		}
	}
	listen := os.Getenv("MR_LISTEN")
	if listen == "" {
		listen = ":8081"
	}
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	config := distributedWorkerConfig{
		Coordinator:      os.Getenv("MR_COORDINATOR"),
		Advertise:        os.Getenv("MR_ADVERTISE"),
		Directory:        os.Getenv("MR_WORKER_DIR"),
		ReduceGroupDelay: delay,
	}
	return runDistributedWorker(listener, config, mapf, reducef)
}

// coordinatorReporter writes progress and events to stderr in either mode.
func coordinatorReporter() *observability.Reporter {
	info, err := os.Stderr.Stat()
	term := os.Getenv("TERM")
	interactive := err == nil && info.Mode()&os.ModeCharDevice != 0 && term != "" && term != "dumb"
	return observability.New(os.Stderr, interactive)
}
