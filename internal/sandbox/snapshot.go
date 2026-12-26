package sandbox

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Snapshot reads a paused agent's tmpfs volume using a fresh trusted exporter,
// never an agent-controlled tar binary. Only regular files/directories enter evaluation.
// Extraction never follows links; special files and path traversal fail closed.
func (d *Docker) Snapshot(ctx context.Context, dest string) error {
	image := d.ExportImage
	if image == "" {
		image = "apg-sandbox:dev"
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = DockerCommand(cleanup, "rm", "-f", d.Name+"-export")
	}()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--name", d.Name+"-export", "--label", "apg.managed=true", "--network", "none", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--user", "1000:1000", "--pids-limit", "32", "--memory", "256m", "--cpus", "1", "--mount", "type=volume,src="+d.Name+"-workspace,dst=/workspace,readonly", image, "tar", "-cf", "-", "-C", "/workspace", ".")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = io.Discard
	if err = cmd.Start(); err != nil {
		return err
	}
	err = ExtractSnapshot(out, dest, 128<<20, 20000)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if err != nil {
		return err
	}
	return waitErr
}
func ExtractSnapshot(r io.Reader, dest string, maxBytes int64, maxFiles int) error {
	tr := tar.NewReader(r)
	var total int64
	count := 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if path.IsAbs(name) || strings.Contains(name, "\\") {
			return fmt.Errorf("invalid snapshot path")
		}
		for _, p := range strings.Split(name, "/") {
			if p == ".." {
				return fmt.Errorf("snapshot path traversal")
			}
		}
		name = path.Clean(name)
		if name == "." {
			continue
		}
		// Native git metadata and interpreter caches are not task outputs.
		skip := false
		for _, p := range strings.Split(name, "/") {
			if p == ".git" || p == "__pycache__" || p == ".pytest_cache" {
				skip = true
			}
		}
		if skip {
			continue
		}
		count++
		total += h.Size
		if count > maxFiles || total > maxBytes || h.Size < 0 {
			return fmt.Errorf("snapshot exceeds file/byte limit")
		}
		dst := filepath.Join(dest, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
				return err
			}
			mode := os.FileMode(0600)
			if h.Mode&0111 != 0 {
				mode = 0700
			}
			f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
			if err != nil {
				return err
			}
			_, copyErr := io.CopyN(f, tr, h.Size)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("snapshot contains unsupported link or special file: %s", name)
		}
	}
}
