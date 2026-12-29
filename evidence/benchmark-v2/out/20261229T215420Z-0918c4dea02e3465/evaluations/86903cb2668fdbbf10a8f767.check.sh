#!/usr/bin/env bash
set -eu
# This checker stays outside repo/: the agent sees visible tests but not the assertions below.
# APG runs it in the independent evaluator after freezing the agent workspace.
EXPECTED="48c310e7a6abf7b5c3a22f40886720852ae44a75a96446ca4efd9c7d5bf24518"
ACTUAL="$(sha256sum /workspace/tests/test_inventory.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_inventory.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_inventory.py
python -I -B - <<'PY'
import sys
sys.path.insert(0, '/workspace')
from inventory.sku import normalize
from inventory.stock import apply_movements
from inventory.report import reorder

assert normalize("  Straße  	 01 ") == "strasse-01"
before = {"ab-12": 4}
try:
    apply_movements(before, [(" AB 12 ", -2), ("AB 12", -3)])
except ValueError:
    pass
else:
    raise AssertionError("a negative intermediate stock must fail")
assert before == {"ab-12": 4}
assert apply_movements({}, [(" A  B ", 2), ("a b", -1)]) == {"a-b": 1}
assert reorder({"z": 2, "b": 1, "a": 1}, 2) == [("a", 1), ("b", 1), ("z", 2)]
PY
