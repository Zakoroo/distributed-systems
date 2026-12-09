package node

import (
	"io"
	"strings"

	"github.com/ergochat/readline"
	"github.com/spf13/cobra"
)

func (n *Node) StartShell(rl *readline.Instance) {
	shellCmd := &cobra.Command{
		Use:          "",
		SilenceUsage: true,
	}
	shellCmd.SetOut(rl.Stdout())
	shellCmd.SetErr(rl.Stderr())

	shellCmd.AddCommand(
		&cobra.Command{
			Use:     "PrintState",
			Aliases: []string{"printstate"},
			Args:    cobra.NoArgs,
			Run:     printUnimplemented,
		},
		&cobra.Command{
			Use:     "Ping <host>:<port>",
			Aliases: []string{"ping"},
			Args:    cobra.ExactArgs(1),
			RunE:    ping,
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

func printUnimplemented(cmd *cobra.Command, _ []string) {
	cmd.Println("Not implemented!")
}

func ping(cmd *cobra.Command, args []string) error {
	address := args[0]
	if err := callRPC(address, rpcServiceName+".Ping", &struct{}{}, &struct{}{}); err != nil {
		cmd.Printf("ping to %s failed\n", address)
		return err
	}
	cmd.Printf("got ping reply from %s\n", address)
	return nil
}
