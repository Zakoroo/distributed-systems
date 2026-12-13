package shell

import (
	"strings"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/files"
	"github.com/spf13/cobra"
)

// lookupCommand prints the assigned owner even when a replica supplied the bytes.
func lookupCommand(store *files.Service) *cobra.Command {
	return &cobra.Command{
		Use:     "Lookup <filename>",
		Aliases: []string{"lookup"},
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, contents, err := store.Lookup(args[0])
			if err != nil {
				return err
			}
			cmd.Printf("Node ID: %s\nAddress: %s\n", owner.ID, owner.Address)
			cmd.Print(contents)
			if contents != "" && !strings.HasSuffix(contents, "\n") {
				cmd.Println()
			}
			return nil
		},
	}
}
