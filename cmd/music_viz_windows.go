//go:build windows

package cmd

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32DLL         = windows.NewLazySystemDLL("kernel32.dll")
	fillConsoleCharProc = kernel32DLL.NewProc("FillConsoleOutputCharacterW")
	fillConsoleAttrProc = kernel32DLL.NewProc("FillConsoleOutputAttribute")
)

// clearConsoleViewport clears the visible console buffer and homes the cursor.
// On Windows it clears the backend buffer through the Console API first, which
// keeps ConPTY from reprinting stale rows after the ANSI clear that follows.
func clearConsoleViewport(out *os.File) {
	if out == nil {
		return
	}
	handle := windows.Handle(out.Fd())
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(handle, &info); err == nil {
		cells := uint32(info.Size.X) * uint32(info.Size.Y)
		if cells > 0 {
			var written uint32
			fillConsoleCharProc.Call(uintptr(handle), uintptr(' '), uintptr(cells), 0, uintptr(unsafe.Pointer(&written)))
			fillConsoleAttrProc.Call(uintptr(handle), uintptr(info.Attributes), uintptr(cells), 0, uintptr(unsafe.Pointer(&written)))
		}
		_ = windows.SetConsoleCursorPosition(handle, windows.Coord{X: 0, Y: 0})
	}
	// Pull a scrolled-up viewport back to the bottom before clearing: home the
	// cursor to the top of the visible viewport, then move down far enough to
	// scroll it to the live bottom.
	fmt.Fprint(out, "\x1b[H\x1b[999B")
	// Always erase scrollback on resize: this is the only reliable way to
	// pull a scrolled-up viewport back to the live bottom in VS Code.
	fmt.Fprint(out, "\x1b[3J\x1b[2J\x1b[H")
}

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

// consoleCursorRow returns the cursor row inside the visible viewport
// (0-based), the viewport width and height, and whether out is a console.
// ConPTY keeps these values in sync across resizes, so the renderer can place
// frames with absolute cursor moves instead of drift-prone relative moves.
func consoleCursorRow(out *os.File) (row, cols, rows int, ok bool) {
	if out == nil {
		return 0, 0, 0, false
	}
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(out.Fd()), &info); err != nil {
		return 0, 0, 0, false
	}
	cols = int(info.Window.Right) - int(info.Window.Left) + 1
	rows = int(info.Window.Bottom) - int(info.Window.Top) + 1
	if cols <= 0 || rows <= 0 {
		return 0, 0, 0, false
	}
	return int(info.CursorPosition.Y) - int(info.Window.Top), cols, rows, true
}
