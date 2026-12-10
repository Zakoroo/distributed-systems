package node

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/ergochat/readline"
	"github.com/spf13/cobra"
)

func (n *Node) StartShell(rl *readline.Instance) {
	defer n.stopObserving()

	for {
		line, err := rl.ReadLine()

		switch err {
		case readline.ErrInterrupt:
			continue
		case nil:
		default:
			return
		}

		args := strings.Fields(line)
		switch {
		case len(args) == 0:
			continue
		case args[0] == "Exit", args[0] == "exit":
			return
		}

		// Each input gets fresh flag values and validation state.
		shellCmd := n.shellCommand(rl.Stdout(), rl.Stderr())
		shellCmd.SetArgs(args)
		shellCmd.Execute()
	}
}

func (n *Node) shellCommand(stdout, stderr io.Writer) *cobra.Command {
	shellCmd := &cobra.Command{
		Use:          "",
		SilenceUsage: true,
	}
	shellCmd.SetOut(stdout)
	shellCmd.SetErr(stderr)

	shellCmd.AddCommand(
		n.printStateCommand(),
		&cobra.Command{
			Use:     "Observe <host>:<port>",
			Aliases: []string{"observe"},
			Short:   "Watch a Chord ring without joining it",
			Args:    cobra.ExactArgs(1),
			RunE:    n.observe,
		},
		&cobra.Command{
			Use:     "Ping <host>:<port>",
			Aliases: []string{"ping"},
			Args:    cobra.ExactArgs(1),
			RunE:    n.ping,
		},
		&cobra.Command{
			Use:     "Lookup <filename>",
			Aliases: []string{"lookup"},
			Args:    cobra.ExactArgs(1),
			RunE:    n.lookupFile,
		},
		&cobra.Command{
			Use:     "StoreFile <path>",
			Aliases: []string{"storefile"},
			Args:    cobra.ExactArgs(1),
			RunE:    n.storeFile,
		},
	)

	return shellCmd
}

func (n *Node) printStateCommand() *cobra.Command {
	var head, tail int
	cmd := &cobra.Command{
		Use:     "PrintState",
		Aliases: []string{"printstate"},
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("head") && head <= 0 {
				return fmt.Errorf("--head must be positive")
			}
			if cmd.Flags().Changed("tail") && tail <= 0 {
				return fmt.Errorf("--tail must be positive")
			}
			return n.printState(cmd, head, tail)
		},
	}
	cmd.Flags().IntVar(&head, "head", 0, "Show the first N entries in each table")
	cmd.Flags().IntVar(&tail, "tail", 0, "Show the last N entries in each table")
	cmd.MarkFlagsMutuallyExclusive("head", "tail")
	return cmd
}

func tableBounds(length, head, tail int) (start, end int) {
	switch {
	case head > 0:
		return 0, min(length, head)
	case tail > 0:
		return max(0, length-tail), length
	default:
		return 0, length
	}
}

func (n *Node) printState(cmd *cobra.Command, head, tail int) error {
	files, err := n.storedFiles()
	if err != nil {
		return err
	}
	n.mu.RLock()
	var b strings.Builder

	fmt.Fprintln(&b, "** Chord Client Info **")
	fmt.Fprintf(&b, "Node ID: %v\n", n.SelfRef.ID)
	fmt.Fprintf(&b, "Address: %v\n", n.SelfRef.Address)
	fmt.Fprintln(&b, "Files:")
	for _, file := range files {
		fmt.Fprintf(&b, "- %s\n", file.Name())
	}

	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "** Successor List **")
	table := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Index\t| Address\t| Node ID")
	start, end := tableBounds(len(n.Successors), head, tail)
	for i := start; i < end; i++ {
		successor := n.Successors[i]
		fmt.Fprintf(table, "%d\t| %s\t| %v\n", i, successor.Address, successor.ID)
	}
	table.Flush()

	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "** Finger Table **")
	fmt.Fprintln(table, "Index\t| Key\t| Address\t| Node ID")
	start, end = tableBounds(len(n.FingerTable), head, tail)
	for i := start; i < end; i++ {
		finger := n.FingerTable[i]
		key := jump(n.SelfRef.ID, i+1)
		fmt.Fprintf(table, "%d\t| %v\t| %s\t| %v\n", i, key, finger.Address, finger.ID)
	}
	table.Flush()

	if observation := n.observation; observation != nil {
		fmt.Fprintf(&b, "\n** Observed Ring (%s) **\n", observation.address)
		switch {
		case !observation.scanned:
			fmt.Fprintln(&b, "Waiting for the first scan")
		case len(observation.peers) == 0:
			fmt.Fprintln(&b, "No reachable nodes")
		default:
			fmt.Fprintf(&b, "%d reachable nodes\n", len(observation.peers))
			fmt.Fprintln(table, "Index\t| Address\t| Node ID")
			start, end = tableBounds(len(observation.peers), head, tail)
			for i := start; i < end; i++ {
				peer := observation.peers[i]
				fmt.Fprintf(table, "%d\t| %s\t| %v\n", i, peer.Address, peer.ID)
			}
			table.Flush()
		}
	}
	n.mu.RUnlock()

	cmd.Print(b.String())
	return nil
}

func (n *Node) ping(cmd *cobra.Command, args []string) error {
	address := args[0]
	if err := callRPC(address, rpcServiceName+".Ping", &struct{}{}, &struct{}{}); err != nil {
		cmd.Printf("ping to %s failed\n", address)
		return err
	}
	cmd.Printf("got ping reply from %s\n", address)
	return nil
}
