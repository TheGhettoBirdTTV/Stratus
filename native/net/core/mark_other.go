//go:build !windows && !darwin

package core

import "os"

// markForeign: Linux has no common mark. A saved file is never one that can be run by opening it.
func markForeign(path string) error { return os.Chmod(path, 0600) }
