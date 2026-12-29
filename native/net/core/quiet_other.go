//go:build !windows

package core

import "os/exec"

func quietly(*exec.Cmd) {}
