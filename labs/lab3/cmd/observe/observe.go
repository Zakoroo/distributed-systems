package observe

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/Zakoroo/distributed-systems/labs/lab3/services/chord"
	"github.com/Zakoroo/distributed-systems/labs/lab3/transport"
	"github.com/spf13/cobra"
)

const observeInterval = time.Second

// NewCommand constructs a read-only viewer that never joins the ring.
func NewCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "observe <host>:<port>",
		Short:   "Display a live view of a Chord ring without joining it",
		Aliases: []string{"Observe"},
		Args:    cobra.ExactArgs(1),
		RunE:    runObserver,
	}
}

// runObserver prints one snapshot to a pipe or refreshes an interactive terminal.
func runObserver(cmd *cobra.Command, args []string) (runErr error) {
	address := args[0]
	if err := transport.ValidateAddress(address); err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(address)
	if host == "" {
		return errors.New("observe address must include a host")
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	out := cmd.OutOrStdout()
	terminal, _ := out.(*os.File)
	if _, _, live := observerTerminalSize(terminal); !live || os.Getenv("TERM") == "dumb" {
		peers := chord.ScanRing(ctx, address, nil)
		if ctx.Err() != nil {
			return nil
		}
		_, err := io.WriteString(out, formatObservedRing(address, peers, 0, 0)+"\n")
		return err
	}

	defer func() {
		_, err := io.WriteString(out, "\x1b[?1049l\x1b[?25h")
		runErr = errors.Join(runErr, err)
	}()
	if _, err := io.WriteString(out, "\x1b[?1049h\x1b[?25l"); err != nil {
		return err
	}

	ticker := time.NewTicker(observeInterval)
	defer ticker.Stop()
	// Keep the last reachable peers as alternate entry points if the seed exits.
	var known []chord.NodeRef
	for {
		peers := chord.ScanRing(ctx, address, known)
		if ctx.Err() != nil {
			return nil
		}
		if len(peers) > 0 {
			known = peers
		}
		width, height, _ := observerTerminalSize(terminal)
		frame := formatObservedRing(address, peers, width, height)
		if _, err := io.WriteString(out, "\x1b[H\x1b[2J"+frame); err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// formatObservedRing returns a complete frame. Zero dimensions leave the table unbounded.
func formatObservedRing(address string, peers []chord.NodeRef, width, height int) string {
	// Escape control characters in addresses received from the ring.
	escape := func(value string) string {
		quoted := strconv.QuoteToASCII(value)
		return quoted[1 : len(quoted)-1]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Chord ring at %s", escape(address))
	if height != 1 {
		rows := len(peers)
		if height > 0 {
			rows = min(rows, max(0, height-3))
		}
		fmt.Fprintf(&b, "\n%d reachable nodes", len(peers))
		if rows < len(peers) {
			fmt.Fprintf(&b, " (showing %d)", rows)
		}
		if height > 0 {
			b.WriteString(" | Ctrl+C to exit")
		}
		if rows > 0 {
			b.WriteByte('\n')
			table := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
			fmt.Fprintln(table, "Address\t| Node ID")
			for _, peer := range peers[:rows] {
				fmt.Fprintf(table, "%s\t| %s\n", escape(peer.Address), peer.ID)
			}
			table.Flush()
		}
	}
	frame := strings.TrimSuffix(b.String(), "\n")
	if width <= 0 {
		return frame
	}
	lines := strings.Split(frame, "\n")
	for i, line := range lines {
		if len(line) > width {
			lines[i] = line[:width-1] + ">"
		}
	}
	return strings.Join(lines, "\n")
}
