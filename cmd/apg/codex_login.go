package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/codexcli"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
)

func codexLoginMain(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: apg codex-login")
		return exitError
	}
	if !isTerminal(os.Stdin) {
		fmt.Fprintln(stderr, "Run apg codex-login in a terminal to complete device sign-in. Do not paste the code into chat.")
		return exitError
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sandbox.ImageID(ctx, codexcli.Image); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if _, err := sandbox.DockerCommand(ctx, "volume", "create", "--label", "apg.managed=true", codexcli.LoginVolume); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	argv := []string{"run", "--rm", "-it", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", "1000:1000", "--pids-limit", "128", "--memory", "1g",
		"--tmpfs", "/tmp:rw,nosuid,nodev,size=64m", "--tmpfs", "/home/apg:rw,nosuid,nodev,size=64m,uid=1000,gid=1000",
		"--mount", "type=volume,src=" + codexcli.LoginVolume + ",dst=/home/apg/.codex", codexcli.Image, "codex", "login", "--device-auth"}
	fmt.Fprintln(stdout, "Sign in to Codex using the displayed device code. APG stores this login in its dedicated Docker volume; no task repository is mounted.")
	cmd := exec.Command("docker", argv...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(stderr, "Codex container login did not complete:", err)
		return exitError
	}
	return exitPass
}
