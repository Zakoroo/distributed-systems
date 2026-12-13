package shell

import (
	"path/filepath"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/files"
	"github.com/spf13/cobra"
)

// storeFileCommand reports the basename used for subsequent lookups.
func storeFileCommand(store *files.Service) *cobra.Command {
	return &cobra.Command{
		Use:     "StoreFile <path>",
		Aliases: []string{"storefile"},
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, err := store.Store(args[0])
			if err != nil {
				return err
			}
			cmd.Printf("Stored %q at %s\n", filepath.Base(args[0]), owner.Address)
			return nil
		},
	}
}
