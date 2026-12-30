#!/usr/bin/env bash
set -eu
EXPECTED="dc1791ec6bc8d8704b7322cbb32a48313bcfe03155e9005a2ad04eaaa67eddf7"
ACTUAL="$(sha256sum /workspace/tests/test_geo.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_geo.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_geo.py
python -I -B - <<'PY'
import math
import sys
sys.path.insert(0, '/workspace')
from geo import circle_area, cm_to_m

for radius in (0, 1, 2.5, -3):
    assert math.isclose(circle_area(radius), math.pi * radius ** 2)
for cm, metres in ((0, 0), (1, 0.01), (-25, -0.25), (1234, 12.34)):
    assert math.isclose(cm_to_m(cm), metres)
PY
