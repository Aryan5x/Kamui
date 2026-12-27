//go:build windows

package cmd

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableVT enables ENABLE_VIRTUAL_TERMINAL_PROCESSING on a Windows console
// handle so ANSI colors and cursor movement work in place. Returns a restore
// function and whether VT processing is available.
func enableVT(out *os.File) (func(), bool) {
	if out == nil {
		return func() {}, false
	}
	handle := windows.Handle(out.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return func() {}, false
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
		return func() {}, true
	}
	if err := windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return func() {}, false
	}
	return func() {
		_ = windows.SetConsoleMode(handle, mode)
	}, true
}
