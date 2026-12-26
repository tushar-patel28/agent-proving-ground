package sandbox

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Docker is a disposable container. Native agents and evaluators never share a
// container, writable volume, process namespace, or host workspace mount.
type Docker struct {
	Name, Image, Network string
	ExportImage          string
	LoginVolume          string
	Native               bool
}

func DockerCommand(ctx context.Context, args ...string) (Result, error) {
	r := Result{Args: append([]string{"docker"}, args...)}
	cmd := exec.CommandContext(ctx, "docker", args...)
	var out, errout bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errout
	err := cmd.Run()
	r.Stdout = out.String()
	r.Stderr = errout.String()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			r.ExitCode = e.ExitCode()
		} else {
			r.ExitCode = -1
		}
	}
	if err != nil {
		return r, fmt.Errorf("docker %s failed (exit %d): %s", args[0], r.ExitCode, r.Stderr)
	}
	return r, nil
}
func ImageID(ctx context.Context, image string) (string, error) {
	r, err := DockerCommand(ctx, "image", "inspect", "--format", "{{.Id}}", image)
	if err != nil {
		return "", fmt.Errorf("image %s is not available locally; build the APG images first", image)
	}
	return string(bytes.TrimSpace([]byte(r.Stdout))), nil
}
func (d *Docker) CreateArgs() []string {
	network := d.Network
	if network == "" {
		network = "none"
	}
	args := []string{"create", "--name", d.Name, "--label", "apg.managed=true", "--network", network,
		"--user", "1000:1000", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "256", "--cpus", "2", "--memory", "2g", "--memory-swap", "2g",
		"--mount", "type=volume,src=" + d.Name + "-workspace,dst=/workspace",
		"--tmpfs", "/tmp:rw,nosuid,nodev,size=256m,mode=1777",
		"--tmpfs", "/home/apg:rw,nosuid,nodev,size=128m,uid=1000,gid=1000,mode=700",
		"--workdir", "/workspace"}
	if d.Native {
		args = append(args, "--init", "--env", "HTTPS_PROXY=http://apg-proxy:3128", "--env", "HTTP_PROXY=http://apg-proxy:3128",
			"--env", "https_proxy=http://apg-proxy:3128", "--env", "http_proxy=http://apg-proxy:3128",
			"--env", "NO_PROXY=localhost,127.0.0.1", "--env", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
		if d.LoginVolume != "" {
			args = append(args, "--mount", "type=volume,src="+d.LoginVolume+",dst=/login,readonly")
		}
	}
	return append(args, d.Image, "sleep", "infinity")
}
func (d *Docker) Start(ctx context.Context) ([]Result, error) {
	var results []Result
	if _, err := DockerCommand(ctx, "volume", "inspect", d.Name+"-workspace"); err == nil {
		return nil, fmt.Errorf("workspace volume already exists")
	}
	volumeArgs := []string{"volume", "create", "--label", "apg.managed=true", "--driver", "local", "--opt", "type=tmpfs", "--opt", "device=tmpfs", "--opt", "o=size=256m,uid=1000,gid=1000,mode=0700", d.Name + "-workspace"}
	for _, args := range [][]string{volumeArgs, d.CreateArgs(), {"start", d.Name}} {
		r, err := DockerCommand(ctx, args...)
		results = append(results, r)
		if err != nil {
			return results, err
		}
	}
	return results, nil
}
func (d *Docker) Exec(ctx context.Context, args ...string) (Result, error) {
	r, err := DockerCommand(ctx, append([]string{"exec", "--workdir", "/workspace", d.Name}, args...)...)
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	if r.ExitCode == 125 || strings.HasPrefix(r.Stderr, "Error response from daemon:") {
		return r, err
	}
	// Nonzero task commands are data, not host execution failures.
	if r.ExitCode >= 0 {
		return r, nil
	}
	return r, err
}
func (d *Docker) CopyIn(ctx context.Context, host, target string) (Result, error) {
	// Docker's archive-copy endpoint refuses a read-only root even when the
	// destination is writable tmpfs. Stream a bounded archive to tar as UID 1000.
	info, err := os.Stat(host)
	if err != nil {
		return Result{}, err
	}
	var data bytes.Buffer
	tw := tar.NewWriter(&data)
	root := filepath.Clean(host)
	dir := target
	var size int64
	count := 0
	add := func(p, name string, info os.FileInfo) error {
		if !info.Mode().IsRegular() && !info.IsDir() {
			return fmt.Errorf("input contains link or special file: %s", p)
		}
		size += info.Size()
		count++
		if size > 128<<20 || count > 20000 {
			return fmt.Errorf("input exceeds archive limit")
		}
		h, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(name)
		h.Uid = 1000
		h.Gid = 1000
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			_, err = io.Copy(tw, f)
			f.Close()
			return err
		}
		return nil
	}
	if info.IsDir() {
		err = filepath.Walk(root, func(p string, i os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			name, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			if name == "." {
				return nil
			}
			return add(p, name, i)
		})
	} else {
		dir = filepath.Dir(target)
		err = add(root, filepath.Base(target), info)
	}
	if err != nil {
		return Result{}, err
	}
	if err = tw.Close(); err != nil {
		return Result{}, err
	}
	args := []string{"exec", "-i", d.Name, "tar", "--no-same-owner", "--no-same-permissions", "-xf", "-", "-C", dir}
	r := Result{Args: append([]string{"docker"}, args...)}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = &data
	var out, errout bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errout
	err = cmd.Run()
	r.Stdout = out.String()
	r.Stderr = errout.String()
	if err != nil {
		r.ExitCode = -1
		return r, fmt.Errorf("copy into container: %w: %s", err, r.Stderr)
	}
	return r, nil
}
func (d *Docker) CopyOut(ctx context.Context, source, host string) (Result, error) {
	return DockerCommand(ctx, "cp", d.Name+":"+source, host)
}
func (d *Docker) Stop(ctx context.Context) (Result, error) {
	r, err := DockerCommand(ctx, "rm", "-f", d.Name)
	v, ve := DockerCommand(ctx, "volume", "rm", d.Name+"-workspace")
	if ve != nil && !strings.Contains(v.Stderr, "no such volume") {
		r.Stderr += v.Stderr
		return r, ve
	}
	return r, err
}
func (d *Docker) Pause(ctx context.Context) (Result, error) {
	return DockerCommand(ctx, "pause", d.Name)
}

// Stream runs a native process and streams stdout without retaining stderr or
// environment values. On cancellation the caller must remove the container:
// killing docker exec alone does not stop the in-container process.
func (d *Docker) Stream(ctx context.Context, input io.Reader, output io.Writer, envNames []string, args ...string) error {
	argv := []string{"exec", "-i", "--workdir", "/workspace"}
	for _, name := range envNames {
		argv = append(argv, "--env", name)
	}
	argv = append(argv, d.Name)
	argv = append(argv, args...)
	cmd := exec.CommandContext(ctx, "docker", argv...)
	cmd.Env = os.Environ()
	cmd.Stdin = input
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run()
}

// Egress connects a model-domain proxy to an internal, per-run network. No
// ports are published. The task container cannot directly reach the internet.
type Egress struct{ Name, Image string }

func (e Egress) Start(ctx context.Context) error {
	commands := [][]string{
		{"network", "create", "--internal", "--label", "apg.managed=true", e.Name},
		{"create", "--name", e.Name + "-proxy", "--label", "apg.managed=true", "--network", "bridge", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "64", "--memory", "128m", "--cpus", "0.5", "--tmpfs", "/tmp:rw,nosuid,nodev,size=16m,mode=1777", e.Image},
		{"network", "connect", "--alias", "apg-proxy", e.Name, e.Name + "-proxy"},
		{"start", e.Name + "-proxy"},
	}
	for _, args := range commands {
		if _, err := DockerCommand(ctx, args...); err != nil {
			return err
		}
	}
	return nil
}
func (e Egress) Stop(ctx context.Context) error {
	_, a := DockerCommand(ctx, "rm", "-f", e.Name+"-proxy")
	_, b := DockerCommand(ctx, "network", "rm", e.Name)
	if a != nil {
		return a
	}
	return b
}
