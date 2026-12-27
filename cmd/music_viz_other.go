//go:build !windows

package cmd

import "os"

// enableVT is a no-op on non-Windows terminals, where ANSI/VT is native.
func enableVT(_ *os.File) (func(), bool) {
	return func() {}, true
}
