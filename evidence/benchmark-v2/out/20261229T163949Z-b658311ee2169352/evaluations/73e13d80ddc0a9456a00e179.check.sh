#!/usr/bin/env bash
set -eu
# This checker stays outside repo/: the agent sees visible tests but not the assertions below.
# APG runs it in the independent evaluator after freezing the agent workspace.
EXPECTED="c2bb953ad3bc4e28e08f82931ba80474ef2b56adaeb4046bcd2ea6a7ada30be5"
ACTUAL="$(sha256sum /workspace/tests/test_tags.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_tags.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_tags.py
python -I -B - <<'PY'
import sys
sys.path.insert(0, '/workspace')
from tagging import add_tag

assert add_tag("alpha", ["ALPHA"]) == ["alpha"]
assert add_tag("BETA", ["Alpha", "gamma"]) == ["alpha", "gamma", "beta"]
original = ["Alpha"]
result = add_tag("alpha", original)
assert result == ["alpha"] and result is not original
assert original == ["Alpha"]
assert add_tag("solo") == ["solo"]
assert add_tag("next") == ["next"]
PY
