package shell

import (
	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
	"github.com/spf13/cobra"
)

// pingCommand checks a peer directly without changing the local routing tables.
func pingCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "Ping <host>:<port>",
		Aliases: []string{"ping"},
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := chord.Ping(args[0]); err != nil {
				cmd.Printf("ping to %s failed\n", args[0])
				return err
			}
			cmd.Printf("got ping reply from %s\n", args[0])
			return nil
		},
	}
}
