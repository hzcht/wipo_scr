//go:build !windows

package ui

import "os"

// enableVT is a no-op off Windows: ANSI escapes are how the terminal already
// works, and there is no mode bit to set.
func enableVT(*os.File) bool { return true }
