"""Release metadata."""

import subprocess
from pathlib import Path


def commit():
    """Return the current git commit hash of this repository, as printed by
    `git rev-parse HEAD` (40 hex characters)."""
    repo = Path(__file__).resolve().parent.parent
    result = subprocess.run(
        ["git", "rev-parse", "HEAD"],
        cwd=repo,
        capture_output=True,
        text=True,
        check=True,
    )
    return result.stdout.strip()
