//go:build !windows

package main

import "errors"

// closeAllClaude is Windows-only for now.
func closeAllClaude() error {
	return errors.New("Close all is only available on Windows")
}

// closeInstanceClaude is Windows-only for now.
func closeInstanceClaude(instance string) error {
	return errors.New("Closing an instance is only available on Windows")
}
