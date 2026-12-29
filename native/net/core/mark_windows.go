package core

import (
	"errors"
	"os"
	"syscall"
)

// markForeign tells Windows that this file came from someone else, the way browsers do, so that it warns before running it
// and opens documents protected. A disk that cannot note it, such as many USB sticks, still gets the file.
func markForeign(path string) error {
	err := os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0600)
	const invalidName, noStreams = syscall.Errno(123), syscall.Errno(1)
	if errors.Is(err, invalidName) || errors.Is(err, noStreams) {
		return nil
	}
	return err
}
