// Package shell builds the interactive commands for a running node.
package shell

import (
	"io"
	"strings"

	"github.com/Zakoroo/distributed-systems/labs/lab3/node"
	"github.com/ergochat/readline"
	"github.com/spf13/cobra"
)

// Run reads commands until Exit or end of input. Ctrl+C cancels the current line.
func Run(n *node.Node, rl *readline.Instance) {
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
		shellCmd := shellCommand(n, rl.Stdout(), rl.Stderr())
		shellCmd.SetArgs(args)
		shellCmd.Execute()
	}
}

// shellCommand creates fresh Cobra flags and routes output through readline.
func shellCommand(n *node.Node, stdout, stderr io.Writer) *cobra.Command {
	shellCmd := &cobra.Command{
		Use:          "",
		SilenceUsage: true,
	}
	shellCmd.SetOut(stdout)
	shellCmd.SetErr(stderr)

	shellCmd.AddCommand(
		printStateCommand(n),
		pingCommand(),
		lookupCommand(n.Files),
		storeFileCommand(n.Files),
	)
	return shellCmd
}
