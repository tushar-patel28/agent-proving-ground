#!/usr/bin/env bash
set -eu
# This checker stays outside repo/: the agent sees visible tests but not the assertions below.
# APG runs it in the independent evaluator after freezing the agent workspace.
EXPECTED="5279b9f3fc22aa3c2b4448e6d4158a99cb7a8e0868e95cb4dd00d867deee81ec"
ACTUAL="$(sha256sum /workspace/tests/test_events.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_events.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_events.py
python -I -B - <<'PY'
import sys
sys.path.insert(0, '/workspace')
from events.parse import parse_line
from events.reduce import latest_by_id
from events.report import summarize

assert parse_line(r"e1|2|plan\|upgrade|4") == ("e1", 2, "plan|upgrade", 4)
for bad in ("e1|x|kind|2", "e1|-1|kind|2", "|1|kind|2", "e1|1||2"):
    try:
        parse_line(bad)
    except ValueError:
        pass
    else:
        raise AssertionError(f"malformed line accepted: {bad!r}")
assert latest_by_id(["a|1|x|1", "a|1|y|2"])["a"] == ("a", 1, "y", 2)
assert summarize(iter([r"a|1|plan\|upgrade|3", r"a|2|plan\|upgrade|5", "b|1|refund|-2"])) == [("plan|upgrade", 5), ("refund", -2)]
PY
