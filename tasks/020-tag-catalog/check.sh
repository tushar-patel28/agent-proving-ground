#!/usr/bin/env bash
set -eu
# This checker stays outside repo/: the agent sees visible tests but not the assertions below.
# APG runs it in the independent evaluator after freezing the agent workspace.
EXPECTED="dccb11be0a36d37ae60e5d5370a19c01926fe88c78469dabff981c38f27ac815"
ACTUAL="$(sha256sum /workspace/tests/test_tags.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_tags.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_tags.py
python -I -B - <<'PY'
import sys
sys.path.insert(0, '/workspace')
from catalog.tags import normalize

assert normalize(["Straße", "STRASSE", "  ", "\tBlue\n", "blue"]) == ["strasse", "blue"]
original = [" X ", "x"]
assert normalize(original) == ["x"]
assert original == [" X ", "x"]
assert normalize(iter(["A", "a", "B"])) == ["a", "b"]
PY
