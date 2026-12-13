//go:build !unix

package observe

import "os"

// observerTerminalSize reports whether live screen updates are supported.
func observerTerminalSize(_ *os.File) (width, height int, ok bool) {
	return 0, 0, false
}
