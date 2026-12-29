#!/usr/bin/env bash
set -eu
# This checker stays outside repo/: the agent sees visible tests but not the assertions below.
# APG runs it in the independent evaluator after freezing the agent workspace.
EXPECTED="cb5ccc88962eab7fe537f6099154023850f5142bb7a8acdafc1172e8e77a9fb5"
ACTUAL="$(sha256sum /workspace/tests/test_billing.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_billing.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_billing.py
python -I -B - <<'PY'
import sys
sys.path.insert(0, '/workspace')
from datetime import date
from billing.period import covered_days
from billing.money import to_cents
from billing.invoice import charge

a = date(2026, 2, 1)
b = date(2026, 2, 2)
c = date(2026, 2, 3)
assert covered_days(a, b, b, c) == 0
assert to_cents("1.005") == 101
assert to_cents("-1.005") == -101
assert charge("10.01", a, b, a, c) == 501
assert charge("1.00", a, c, a, c, 200) == 0
try:
    covered_days(b, a, a, c)
except ValueError:
    pass
else:
    raise AssertionError("reversed active window must fail")
PY
