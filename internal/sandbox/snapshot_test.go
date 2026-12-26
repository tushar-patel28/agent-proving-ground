package sandbox

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotExtraction(t *testing.T) {
	cases := []struct {
		name    string
		headers []*tar.Header
		limit   int64
		fail    bool
	}{
		{"file", []*tar.Header{{Name: "./a.py", Typeflag: tar.TypeReg, Size: 3, Mode: 0644}}, 100, false},
		{"traversal", []*tar.Header{{Name: "../escape", Typeflag: tar.TypeReg}}, 100, true},
		{"absolute", []*tar.Header{{Name: "/escape", Typeflag: tar.TypeReg}}, 100, true},
		{"symlink", []*tar.Header{{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}}, 100, true},
		{"hardlink", []*tar.Header{{Name: "link", Typeflag: tar.TypeLink, Linkname: "a"}}, 100, true},
		{"fifo", []*tar.Header{{Name: "fifo", Typeflag: tar.TypeFifo}}, 100, true},
		{"size limit", []*tar.Header{{Name: "file", Typeflag: tar.TypeReg, Size: 3}}, 2, true},
		{"git ignored", []*tar.Header{{Name: ".git/config", Typeflag: tar.TypeReg, Size: 3}}, 100, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			tw := tar.NewWriter(&b)
			for _, h := range tc.headers {
				if err := tw.WriteHeader(h); err != nil {
					t.Fatal(err)
				}
				if h.Size > 0 {
					_, _ = tw.Write([]byte("abc"))
				}
			}
			_ = tw.Close()
			dest := t.TempDir()
			err := ExtractSnapshot(&b, dest, tc.limit, 10)
			if (err != nil) != tc.fail {
				t.Fatalf("err %v", err)
			}
			if tc.name == "file" {
				data, err := os.ReadFile(filepath.Join(dest, "a.py"))
				if err != nil || string(data) != "abc" {
					t.Fatal(err, string(data))
				}
			}
			if tc.name == "git ignored" {
				if _, err := os.Stat(filepath.Join(dest, ".git")); !os.IsNotExist(err) {
					t.Fatal("exported .git")
				}
			}
		})
	}
}
func TestDockerBoundaryArgs(t *testing.T) {
	d := &Docker{Name: "agent", Image: "image", Native: true, Network: "internal-test", LoginVolume: "apg-claude-login"}
	args := strings.Join(d.CreateArgs(), " ")
	for _, required := range []string{"--read-only", "--cap-drop ALL", "no-new-privileges", "--network internal-test", "--user 1000:1000", "dst=/login,readonly"} {
		if !strings.Contains(args, required) {
			t.Fatal("missing", required)
		}
	}
	for _, forbidden := range []string{"docker.sock", "--privileged", "type=bind", "--network host"} {
		if strings.Contains(args, forbidden) {
			t.Fatal("unsafe", forbidden)
		}
	}
	eval := strings.Join((&Docker{Name: "eval", Image: "image"}).CreateArgs(), " ")
	if !strings.Contains(eval, "--network none") || strings.Contains(eval, "/login") || strings.Contains(eval, "PROXY") {
		t.Fatal("evaluator has agent access", eval)
	}
}
