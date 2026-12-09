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

	for {
		line, err := rl.ReadLine()

		switch err {
		case readline.ErrInterrupt:
			continue
		case io.EOF:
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
			Use:     "Ping <host>:<port>",
			Aliases: []string{"ping"},
			Args:    cobra.ExactArgs(1),
			RunE:    n.ping,
		},
		&cobra.Command{
			Use:     "Lookup <filename>",
			Aliases: []string{"lookup"},
			Args:    cobra.ExactArgs(1),
			Run:     printUnimplemented,
		},
		&cobra.Command{
			Use:     "StoreFile <filename>",
			Aliases: []string{"storefile"},
			Args:    cobra.ExactArgs(1),
			Run:     printUnimplemented,
		},
	)

	return shellCmd
}

func printUnimplemented(cmd *cobra.Command, _ []string) {
	cmd.Println("Not implemented!")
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
	n.mu.RLock()
	var b strings.Builder

	fmt.Fprintln(&b, "** Chord Client Info **")
	fmt.Fprintf(&b, "Node ID: %v\n", n.SelfRef.ID)
	fmt.Fprintf(&b, "Address: %v\n", n.SelfRef.Address)
	fmt.Fprintln(&b, "Files:")
	for _, filename := range n.Files {
		fmt.Fprintf(&b, "- %v\n", filename)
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
