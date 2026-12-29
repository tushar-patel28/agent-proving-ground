#!/usr/bin/env bash
set -eu
# This checker stays outside repo/: the agent sees visible tests but not the assertions below.
# APG runs it in the independent evaluator after freezing the agent workspace.
EXPECTED="3968968e7a3a4452f0c7b3ced58efd108fd0564b869f8fd8e13f2a886e9939a0"
ACTUAL="$(sha256sum /workspace/tests/test_paths.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_paths.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_paths.py
python -I -B - <<'PY'
import sys
sys.path.insert(0, '/workspace')
from archive.paths import safe_join

assert safe_join("/workspace/out", "a//./b") == "/workspace/out/a/b"
for bad in ("a/../b", r"a\..\b", "a\x00b", ".", "", "//server/file"):
    try:
        safe_join("/workspace/out", bad)
    except ValueError:
        pass
    else:
        raise AssertionError(f"unsafe member accepted: {bad!r}")
try:
    safe_join("relative/root", "file")
except ValueError:
    pass
else:
    raise AssertionError("relative root accepted")
PY
