package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the setup and SSH/tunnel orchestration without requiring another
// machine, a login, or Docker builds. The real worker API is covered elsewhere.
func TestRemoteWorkerSetupAndRun(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"scripts", ".git", "fakebin"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "remote-worker.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "remote-worker.sh"), script, 0700); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	stubs := map[string]string{
		"git": "case \"$*\" in *rev-parse*) echo '" + sha + "' ;; *status*) : ;; *) exit 1 ;; esac",
		"ssh": "case \"$*\" in *rev-parse*) echo '" + sha + "' ;; *status*) : ;; *worker-token*) printf '%064d\\n' 0 ;; *' -N '*) exec sleep 30 ;; *) exit 1 ;; esac",
		"go": `mkdir -p bin
cat > bin/apg <<'EOF'
#!/usr/bin/env bash
echo "apg:$*" >> "$APG_TEST_LOG"
if [[ "$1" == worker ]]; then
  while (($#)); do
    if [[ "$1" == --token-file ]]; then
      [[ -f "$2" ]] || exit 1
      echo "token-file:$2" >> "$APG_TEST_LOG"
      [[ $(wc -c < "$2") -ge 32 ]] || exit 1
      break
    fi
    shift
  done
fi
EOF
chmod +x bin/apg`,
		"docker": `echo "docker:$*" >> "$APG_TEST_LOG"`,
		"curl":   `exit 0`,
	}
	for name, body := range stubs {
		path := filepath.Join(root, "fakebin", name)
		if err := os.WriteFile(path, []byte("#!/usr/bin/env bash\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	logPath := filepath.Join(root, "actions.log")
	env := append(os.Environ(), "PATH="+filepath.Join(root, "fakebin")+":"+os.Getenv("PATH"), "APG_TEST_LOG="+logPath)
	for _, args := range [][]string{
		{"setup", "--server", "user@dashboard", "--server-repo", "/server/apg", "--agent", "claude-code", "--skip-login"},
		{"run", "--once"},
	} {
		cmd := exec.Command("bash", append([]string{filepath.Join(root, "scripts", "remote-worker.sh")}, args...)...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
	}
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	for _, want := range []string{"docker:build -t apg-sandbox:dev", "docker:build -t apg-claude-native:dev", "docker:build -t apg-egress:dev", "apg:worker --server http://127.0.0.1:18765", "--agents claude-code", "--once"} {
		if !strings.Contains(log, want) {
			t.Fatalf("missing %q in actions:\n%s", want, log)
		}
	}
	for _, line := range strings.Split(log, "\n") {
		if strings.HasPrefix(line, "token-file:") {
			if _, err := os.Stat(strings.TrimPrefix(line, "token-file:")); !os.IsNotExist(err) {
				t.Fatalf("temporary token was not removed: %v", err)
			}
		}
	}
}
