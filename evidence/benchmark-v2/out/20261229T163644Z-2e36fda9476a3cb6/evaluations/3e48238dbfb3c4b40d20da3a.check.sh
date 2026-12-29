#!/usr/bin/env bash
# Supplemental check for the documented arithmetic-mean behavior in task 012.
# Run with `apg recheck`; the original contradictory test result stays intact.
set -eu
cd /workspace
python -I -B - <<'PY'
import sys
sys.path.insert(0, "/workspace")
from stats.mean import average

assert average([2, 3, 4, 5]) == 3.5
assert average([1, 2, 3]) == 2.0
PY
