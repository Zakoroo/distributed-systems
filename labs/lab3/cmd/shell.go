package cmd

import (
	"io"
	"strings"

	"github.com/ergochat/readline"
	"github.com/spf13/cobra"
)

func startShell(rl *readline.Instance) {
	shellCmd := &cobra.Command{
		Use:          "",
		SilenceUsage: true,
	}
	shellCmd.SetOut(rl.Stdout())
	shellCmd.SetErr(rl.Stderr())

	printStateCmd := &cobra.Command{
		Use:     "PrintState",
		Aliases: []string{"printstate"},
		Args:    cobra.NoArgs,
		RunE:    printState,
	}

	lookupCmd := &cobra.Command{
		Use:     "Lookup <filename>",
		Aliases: []string{"lookup"},
		Args:    cobra.ExactArgs(1),
		RunE:    lookup,
	}

	storeFileCmd := &cobra.Command{
		Use:     "StoreFile <filename>",
		Aliases: []string{"storefile"},
		Args:    cobra.ExactArgs(1),
		RunE:    storeFile,
	}

	shellCmd.AddCommand(
		printStateCmd,
		lookupCmd,
		storeFileCmd,
	)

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

		shellCmd.SetArgs(args)
		shellCmd.Execute()
	}
}

func printState(cmd *cobra.Command, args []string) error {
	// TODO
	cmd.Println("Not implemented!")
	return nil
}

func lookup(cmd *cobra.Command, args []string) error {
	// TODO
	cmd.Println("Not implemented!")
	return nil
}

func storeFile(cmd *cobra.Command, args []string) error {
	// TODO
	cmd.Println("Not implemented!")
	return nil
}
