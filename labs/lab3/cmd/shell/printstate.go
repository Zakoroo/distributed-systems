package shell

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/Zakoroo/distributed-systems/labs/lab3/node"
	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
	"github.com/spf13/cobra"
)

// printStateCommand scopes the table flags to a single invocation.
func printStateCommand(n *node.Node) *cobra.Command {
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
			return printState(n, cmd, head, tail)
		},
	}
	cmd.Flags().IntVar(&head, "head", 0, "Show the first N entries in each table")
	cmd.Flags().IntVar(&tail, "tail", 0, "Show the last N entries in each table")
	cmd.MarkFlagsMutuallyExclusive("head", "tail")
	return cmd
}

// tableBounds converts a head or tail request into a half-open slice range.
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

// printState formats snapshots after the services have released their locks.
func printState(n *node.Node, cmd *cobra.Command, head, tail int) error {
	files, err := n.Files.List()
	if err != nil {
		return err
	}
	self := n.Chord.Self()
	successors, fingers := n.Chord.Tables()
	var b strings.Builder

	fmt.Fprintln(&b, "** Chord Client Info **")
	fmt.Fprintf(&b, "Node ID: %v\n", self.ID)
	fmt.Fprintf(&b, "Address: %v\n", self.Address)
	fmt.Fprintln(&b, "Files:")
	for _, file := range files {
		fmt.Fprintf(&b, "- %s\n", file.Name())
	}

	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "** Successor List **")
	table := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Index\t| Address\t| Node ID")
	start, end := tableBounds(len(successors), head, tail)
	for i := start; i < end; i++ {
		successor := successors[i]
		fmt.Fprintf(table, "%d\t| %s\t| %v\n", i, successor.Address, successor.ID)
	}
	table.Flush()

	fmt.Fprintln(&b)
	fmt.Fprintln(&b, "** Finger Table **")
	fmt.Fprintln(table, "Index\t| Key\t| Address\t| Node ID")
	start, end = tableBounds(len(fingers), head, tail)
	for i := start; i < end; i++ {
		finger := fingers[i]
		key := chord.FingerStart(self.ID, i+1)
		fmt.Fprintf(table, "%d\t| %v\t| %s\t| %v\n", i, key, finger.Address, finger.ID)
	}
	table.Flush()

	cmd.Print(b.String())
	return nil
}
