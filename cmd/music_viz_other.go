//go:build !windows

package cmd

import (
	"fmt"
	"os"
)

// enableVT is a no-op on non-Windows terminals, where ANSI/VT is native.
func enableVT(_ *os.File) (func(), bool) {
	return func() {}, true
}

// consoleCursorRow is unavailable off Windows; those terminals keep using the
// relative redraw fallback but switch to absolute row moves after a resize.
func consoleCursorRow(_ *os.File) (row, cols, rows int, ok bool) {
	return 0, 0, 0, false
}

func clearConsoleViewport(out *os.File) {
	if out == nil {
		return
	}
	fmt.Fprint(out, "\x1b[H\x1b[999B")
	fmt.Fprint(out, "\x1b[3J\x1b[2J\x1b[H")
}
