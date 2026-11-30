package coordinator

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"6.5840/mr/internal/transport"
	"6.5840/observability"
)

// RunCoordinator parses command arguments and serves the checkpointed job over TCP.
func RunCoordinator(args []string) error {
	flags := flag.NewFlagSet("mrcoordinator", flag.ContinueOnError)

	listen := flags.String(
		"listen",
		os.Getenv("MR_BIND_ADDRESS"),
		"TCP bind address (or MR_BIND_ADDRESS)",
	)

	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: mrcoordinator [--listen host:port] [input files...]")
		flags.PrintDefaults()
	}

	if err := flags.Parse(args); err != nil {
		return err
	}

	if err := transport.ValidateBind(*listen); err != nil {
		return fmt.Errorf("coordinator --listen or MR_BIND_ADDRESS: %w", err)
	}

	nReduce := 10
	if value := os.Getenv("MR_REDUCE_TASK_COUNT"); value != "" {
		count, err := strconv.Atoi(value)
		if err != nil || count <= 0 {
			return fmt.Errorf("MR_REDUCE_TASK_COUNT must be a positive integer")
		}
		nReduce = count
	}

	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	defer listener.Close()

	c, err := openCoordinator(os.Getenv("MR_JOB_DIR"), flags.Args(), nReduce, coordinatorReporter())
	if err != nil {
		return err
	}
	handler, err := c.Handler()
	if err != nil {
		return err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second}
	return server.Serve(listener)
}

// coordinatorReporter writes progress and events to stderr.
func coordinatorReporter() *observability.Reporter {
	info, err := os.Stderr.Stat()
	term := os.Getenv("TERM")
	interactive := err == nil && info.Mode()&os.ModeCharDevice != 0 && term != "" && term != "dumb"
	return observability.New(os.Stderr, interactive)
}
