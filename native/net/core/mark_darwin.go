package core

import (
	"fmt"
	"os/exec"
	"runtime"
	"time"
)

// markForeign tells macOS that this file came from someone else, the way browsers do, so that it checks before opening it.
func markForeign(path string) error {
	if runtime.GOOS != "darwin" {
		return nil // iPhones open everything inside one app
	}
	exec.Command("/usr/bin/xattr", "-w", "com.apple.quarantine", fmt.Sprintf("0081;%x;Strata;", time.Now().Unix()), path).Run() // some disks cannot note it
	return nil
}
