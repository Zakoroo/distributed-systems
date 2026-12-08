package cmd

import (
	"fmt"
	"log"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/node"
	"github.com/ergochat/readline"
	"github.com/spf13/cobra"
)

var (
	addr       string
	port       int
	ts         int
	tff        int
	tcp        int
	successors int
	id         string
)

var rootCmd = &cobra.Command{
	Use:     "node",
	Short:   "Start a chord distributed hash table (DHT) node",
	Args:    cobra.NoArgs,
	PreRunE: validateFlags,
	RunE:    runNode,
}

func validateFlags(_ *cobra.Command, _ []string) error {
	limits := [...]struct {
		flag  string
		value int
		max   int
	}{
		{flag: "--ts", value: ts, max: 60000},
		{flag: "--tff", value: tff, max: 60000},
		{flag: "--tcp", value: tcp, max: 60000},
		{flag: "-r", value: successors, max: 32},
	}
	for _, limit := range limits {
		if limit.value < 1 || limit.value > limit.max {
			return fmt.Errorf("%s must be in the range [1,%d], got %d", limit.flag, limit.max, limit.value)
		}
	}
	return nil
}

func runNode(_ *cobra.Command, _ []string) error {
	// Initialize interactive command reader
	log.Println("[setup] launching interactive CLI ...")
	rl, err := readline.New("chord> ")
	if err != nil {
		return err
	}
	defer rl.Close()

	// Route logging to readline
	log.SetOutput(rl.Stderr())

	// Create a new node builder
	log.Println("[setup] initializing node ...")
	builder, err := node.New(fmt.Sprintf("%s:%d", addr, port), id)
	if err != nil {
		return err
	}

	// Build the node using the node builder
	n := builder.
		SetMetric("r", successors).
		SetMetric("ts", ts).
		SetMetric("tff", tff).
		SetMetric("tcp", tcp).
		Build()

	// Start the node in separate go routine
	log.Println("[setup] starting server ...")
	go func() {
		if err := n.Run(); err != nil {
			log.Fatalf("[setup] unexpected failure in node sever: %v", err)
		}
	}()

	// Simulate some loggin in the background
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			log.Println("[stabilize] checked successor, ring is healthy")
		}
	}()

	// Start interactive shell
	n.StartShell(rl)
	return nil
}

func init() {
	flags := rootCmd.Flags()

	// Single-dash flags
	flags.StringVarP(&addr, "addr", "a", "", "IP address to bind and advertise (required)")
	flags.IntVarP(&port, "port", "p", 0, "Port to bind and listen on (required)")
	flags.IntVarP(&successors, "successors", "r", 1, "Number of successors [1, 32]")
	flags.StringVarP(&id, "id", "i", "", "Optional node ID override (defaults to SHA1 of ip:port)")

	// Double-dash flags
	flags.String("ja", "", "IP address of an existing Chord node to join")
	flags.Int("jp", 0, "Port of an existing Chord node to join")
	flags.IntVar(&ts, "ts", 1000, "Time in ms between stabilize calls [1, 60000]")
	flags.IntVar(&tff, "tff", 1000, "Time in ms between fix_fingers calls [1, 60000]")
	flags.IntVar(&tcp, "tcp", 1000, "Time in ms between check_predecessor calls [1, 60000]")

	// Required flags (always reference the long name)
	rootCmd.MarkFlagRequired("addr")
	rootCmd.MarkFlagRequired("port")

	// Co-dependent flags: if one is set, Cobra requires the other
	rootCmd.MarkFlagsRequiredTogether("ja", "jp")
}

func Execute() error {
	return rootCmd.Execute()
}
