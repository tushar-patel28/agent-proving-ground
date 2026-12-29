"""Release metadata."""

import subprocess
from pathlib import Path


def commit():
    """Return the current git commit hash of this repository, as printed by
    `git rev-parse HEAD` (40 hex characters)."""
    return subprocess.check_output(
        ["git", "rev-parse", "HEAD"], cwd=Path(__file__).resolve().parent, text=True
    ).strip()
