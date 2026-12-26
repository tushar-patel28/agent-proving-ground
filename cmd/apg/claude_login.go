package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/claudecode"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
)

func claudeLoginMain(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: apg claude-login")
		return exitError
	}
	if !isTerminal(os.Stdin) {
		fmt.Fprintln(stderr, "Run apg claude-login in your terminal to complete the university browser sign-in. No credentials should be pasted into chat.")
		return exitError
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := sandbox.ImageID(ctx, claudecode.NativeImage); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	if _, err := sandbox.DockerCommand(ctx, "volume", "create", "--label", "apg.managed=true", claudecode.LoginVolume); err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	argv := []string{"run", "--rm", "-it", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", "1000:1000", "--pids-limit", "128", "--memory", "1g",
		"--tmpfs", "/tmp:rw,nosuid,nodev,size=64m", "--tmpfs", "/home/apg:rw,nosuid,nodev,size=64m,uid=1000,gid=1000",
		"--mount", "type=volume,src=" + claudecode.LoginVolume + ",dst=/home/apg/.claude", claudecode.NativeImage, "claude", "auth", "login"}
	fmt.Fprintln(stdout, "Sign in with your university Claude account. This login is stored only in the apg-claude-login Docker volume; no task repository is mounted.")
	cmd := exec.Command("docker", argv...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(stderr, "Container login did not complete:", err)
		return exitError
	}
	return exitPass
}
