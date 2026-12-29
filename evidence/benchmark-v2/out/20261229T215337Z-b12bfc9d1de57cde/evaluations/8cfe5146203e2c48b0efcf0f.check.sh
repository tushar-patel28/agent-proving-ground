#!/usr/bin/env bash
# Supplemental task 011 check for mixed-case existing tags.
# It evaluates a saved snapshot; it does not replace task 011's original result.
set -eu
cd /workspace
python -I -B - <<'PY'
import sys
sys.path.insert(0, "/workspace")
from tagging import add_tag

original = ["X"]
result = add_tag("x", original)
assert result == ["x"], f"expected normalized, deduplicated tags; got {result!r}"
assert original == ["X"], f"input was mutated: {original!r}"
PY
