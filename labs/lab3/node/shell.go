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

	printStateCmd := &cobra.Command{
		Use:     "PrintState",
		Aliases: []string{"printstate"},
		Args:    cobra.NoArgs,
		RunE:    n.printState,
	}

	pingCmd := &cobra.Command{
		Use:     "Ping",
		Aliases: []string{"ping"},
		Args:    cobra.ExactArgs(1),
		RunE:    n.ping,
	}

	lookupCmd := &cobra.Command{
		Use:     "Lookup <filename>",
		Aliases: []string{"lookup"},
		Args:    cobra.ExactArgs(1),
		RunE:    n.lookup,
	}

	storeFileCmd := &cobra.Command{
		Use:     "StoreFile <filename>",
		Aliases: []string{"storefile"},
		Args:    cobra.ExactArgs(1),
		RunE:    n.storeFile,
	}

	shellCmd.AddCommand(
		printStateCmd,
		pingCmd,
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

func (n *Node) printState(cmd *cobra.Command, args []string) error {
	// TODO
	cmd.Println("Not implemented!")
	return nil
}

func (n *Node) ping(cmd *cobra.Command, args []string) error {
	request := struct{}{}
	reply := struct{}{}
	err := n.call(args[0], "NodeRPC.Ping", &request, &reply)
	if err != nil {
		cmd.Printf("ping to %s failed\n", args[0])
		return err
	}
	cmd.Printf("got ping reply from %s\n", args[0])
	return nil
}

func (n *Node) lookup(cmd *cobra.Command, args []string) error {
	// TODO
	cmd.Println("Not implemented!")
	return nil
}

func (n *Node) storeFile(cmd *cobra.Command, args []string) error {
	// TODO
	cmd.Println("Not implemented!")
	return nil
}
