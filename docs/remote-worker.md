# Remote worker setup

APG's dashboard can queue a controlled experiment while another computer runs
the agent and evaluator containers. The dashboard stays on `127.0.0.1`; the
worker uses SSH to reach it. This is a single-user setup. The worker machine
needs Docker, Go 1.27.3 or newer, Git, SSH, curl, and access to this repository's
Git remote. The dashboard machine must accept SSH connections from the worker.

## Prepare the dashboard

From a clean, committed and pushed APG checkout on the dashboard machine:

```sh
./bin/apg web
```

APG creates `traces/worker-token` with private file permissions. Keep the web
server running. Note the dashboard machine's SSH name and the absolute path to
its APG checkout. The worker setup checks that this checkout is clean and uses
its exact Git commit, so both machines have matching task definitions and
checkers. Commit and push any dashboard changes before setup.

## Prepare the worker

Clone APG on the worker machine, then run:

```sh
git clone https://github.com/tushar-patel28/agent-proving-ground.git
cd agent-proving-ground
scripts/remote-worker.sh setup \
  --server your-user@dashboard-machine \
  --server-repo /absolute/path/to/agent-proving-ground \
  --agent claude-code
```

Choose `codex` or `both` for other agent coverage. Setup fetches the dashboard
revision from the Git remote and checks it out on the worker, builds APG and
the selected Docker images, then starts the selected CLI's interactive login.
Use your own account on the worker machine. Login lives in that machine's
dedicated Docker volume; it is never copied from the dashboard. If you already
signed in there, pass `--skip-login` to keep that login. Re-run setup after the
dashboard checkout changes. The server repository path currently supports
ordinary absolute paths without spaces.

The setup command writes only connection settings and the revision to the
private, ignored `.apg-worker.conf`. It does not store the worker token.

## Connect and run

From the worker checkout:

```sh
scripts/remote-worker.sh run
```

The command reads the dashboard's worker token over SSH into a temporary file,
opens a local SSH tunnel on port 18765, waits for the dashboard, and starts the
worker. The temporary token and tunnel are removed when it stops. Use
`--local-port <port>` if 18765 is taken. Use `--once` to claim at most one job
and exit; if the queue is empty, it exits without running an experiment. First
connect with `ssh your-user@dashboard-machine` to accept the host key and
confirm SSH key authentication works without a password prompt. If the
dashboard uses a different web port, pass `--server-port <port>` during setup.

Start an experiment in the dashboard UI. A Claude-only worker leaves Codex jobs
queued, and a Codex-only worker leaves Claude jobs queued. Each job still checks
the task and checker fingerprints before execution. Its events, patch, frozen
files, and evaluation upload to the dashboard; the worker keeps its own local
`traces/` and `out/` while it runs. The evaluator never receives the agent
login. A disconnected worker's lease expires and APG can retry the job; that
can spend model usage again if the first attempt did not commit a result.

The tunnel protects the token on the network and keeps the web service private.
Anyone who can read the token can claim jobs and upload evidence, so restrict
SSH access and do not share the token. This flow does not expose the dashboard
to the public internet or add user accounts.
