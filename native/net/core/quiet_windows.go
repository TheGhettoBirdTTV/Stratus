package core

import (
	"os/exec"
	"syscall"
)

// quiet keeps Tor from opening a console window.
func quietly(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
