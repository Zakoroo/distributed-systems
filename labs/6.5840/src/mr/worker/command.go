package worker

import (
	"flag"
	"fmt"
	"net"
	"os"
	"time"

	"6.5840/mr/internal/transport"
)

// ParseWorkerCommand reads worker flags and their environment defaults.
// The advertised port supplies the local bind port unless a bind is configured.
func ParseWorkerCommand(args []string) (WorkerConfig, string, error) {
	flags := flag.NewFlagSet("mrworker", flag.ContinueOnError)
	var config WorkerConfig

	flags.StringVar(
		&config.Listen,
		"listen",
		os.Getenv("MR_BIND_ADDRESS"),
		"TCP bind address (or MR_BIND_ADDRESS)",
	)

	flags.StringVar(
		&config.Coordinator,
		"coordinator",
		os.Getenv("MR_COORDINATOR_ADDRESS"),
		"coordinator address (or MR_COORDINATOR_ADDRESS)",
	)

	flags.StringVar(
		&config.Advertise,
		"advertise",
		os.Getenv("MR_WORKER_ADVERTISED_ADDRESS"),
		"worker address reachable by peers (or MR_WORKER_ADVERTISED_ADDRESS)",
	)

	flags.Usage = func() {
		fmt.Fprintln(
			flags.Output(),
			"Usage: mrworker [--coordinator host:port] [--advertise host:port] [--listen host:port] plugin.so",
		)
		flags.PrintDefaults()
	}

	if err := flags.Parse(args); err != nil {
		return config, "", err
	}
	if err := transport.ValidateEndpoint(config.Coordinator); err != nil {
		return config, "", fmt.Errorf("worker --coordinator or MR_COORDINATOR_ADDRESS: %w", err)
	}
	if err := transport.ValidateEndpoint(config.Advertise); err != nil {
		return config, "", fmt.Errorf("worker --advertise or MR_WORKER_ADVERTISED_ADDRESS: %w", err)
	}
	if config.Listen == "" {
		_, port, _ := net.SplitHostPort(config.Advertise)
		config.Listen = net.JoinHostPort("", port)
	}
	if err := transport.ValidateBind(config.Listen); err != nil {
		return config, "", fmt.Errorf("worker --listen or MR_BIND_ADDRESS: %w", err)
	}
	if flags.NArg() != 1 {
		return config, "", fmt.Errorf("mrworker requires one plugin file")
	}
	config.Directory = os.Getenv("MR_WORKER_DIR")
	if config.Directory == "" {
		return config, "", fmt.Errorf("MR_WORKER_DIR must name the worker's local directory")
	}
	if value := os.Getenv("MR_REDUCE_GROUP_DELAY"); value != "" {
		delay, err := time.ParseDuration(value)
		if err != nil || delay < 0 {
			return config, "", fmt.Errorf("MR_REDUCE_GROUP_DELAY must be a nonnegative duration")
		}
		config.ReduceGroupDelay = delay
	}
	return config, flags.Arg(0), nil
}
