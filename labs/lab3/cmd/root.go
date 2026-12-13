package cmd

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/cmd/observe"
	"github.com/Zakoroo/distributed-systems/labs/lab3/cmd/shell"
	"github.com/Zakoroo/distributed-systems/labs/lab3/node"
	"github.com/ergochat/readline"
	"github.com/spf13/cobra"
)

var (
	addr       string
	port       int
	ja         string
	jp         int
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

// validateFlags enforces the lab limits before converting milliseconds to durations.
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

// runNode connects the shell and server to the same shutdown signal.
func runNode(cmd *cobra.Command, _ []string) (runErr error) {
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Println("[setup] launching interactive CLI ...")
	rl, err := readline.New("chord> ")
	if err != nil {
		return err
	}
	defer rl.Close()

	// Route logging to readline
	log.SetOutput(rl.Stderr())

	log.Println("[setup] initializing node ...")
	n, err := node.New(node.Config{
		Address:                  net.JoinHostPort(addr, strconv.Itoa(port)),
		ID:                       id,
		Successors:               successors,
		StabilizeInterval:        time.Duration(ts) * time.Millisecond,
		FixFingersInterval:       time.Duration(tff) * time.Millisecond,
		CheckPredecessorInterval: time.Duration(tcp) * time.Millisecond,
	})
	if err != nil {
		return err
	}
	defer func() {
		if err := n.Files.Close(); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("clean up node storage: %w", err))
		}
	}()

	if ja != "" || jp != 0 {
		log.Println("[setup] joining chord ...")
		joinAddress := net.JoinHostPort(ja, strconv.Itoa(jp))
		if err := n.Chord.Join(joinAddress); err != nil {
			return err
		}
	}
	log.Println("[setup] starting server ...")
	listener, err := net.Listen("tcp", n.Chord.Self().Address)
	if err != nil {
		return err
	}
	go func() {
		defer stop()
		shell.Run(n, rl)
	}()
	return n.Serve(ctx, listener)
}

func init() {
	rootCmd.AddCommand(observe.NewCommand())

	flags := rootCmd.Flags()

	// Single-dash flags
	flags.StringVarP(&addr, "addr", "a", "", "IP address to bind and advertise (required)")
	flags.IntVarP(&port, "port", "p", 0, "Port to bind and listen on (required)")
	flags.IntVarP(&successors, "successors", "r", 1, "Number of successors [1, 32]")
	flags.StringVarP(&id, "id", "i", "", "Optional node ID override (defaults to SHA1 of ip:port)")

	// Double-dash flags
	flags.StringVar(&ja, "ja", "", "IP address of an existing Chord node to join")
	flags.IntVar(&jp, "jp", 0, "Port of an existing Chord node to join")
	flags.IntVar(&ts, "ts", 1000, "Time in ms between stabilize calls [1, 60000]")
	flags.IntVar(&tff, "tff", 1000, "Time in ms between fix_fingers calls [1, 60000]")
	flags.IntVar(&tcp, "tcp", 1000, "Time in ms between check_predecessor calls [1, 60000]")

	// Required flags (always reference the long name)
	rootCmd.MarkFlagRequired("addr")
	rootCmd.MarkFlagRequired("port")

	// Co-dependent flags: if one is set, Cobra requires the other
	rootCmd.MarkFlagsRequiredTogether("ja", "jp")
}

// Execute runs the root command or a standalone subcommand.
func Execute() error {
	return rootCmd.Execute()
}
