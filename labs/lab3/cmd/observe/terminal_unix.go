//go:build unix

package observe

import (
	"os"

	"golang.org/x/sys/unix"
)

// observerTerminalSize reports whether live screen updates are supported.
func observerTerminalSize(file *os.File) (width, height int, ok bool) {
	if file == nil {
		return 0, 0, false
	}
	size, err := unix.IoctlGetWinsize(int(file.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, false
	}
	width, height = int(size.Col), int(size.Row)
	if width == 0 {
		width = 80
	}
	if height == 0 {
		height = 24
	}
	return width, height, true
}
