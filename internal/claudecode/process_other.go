//go:build !darwin && !linux

package claudecode

import "os/exec"

func configureProcess(cmd *exec.Cmd) {}
