#!/usr/bin/env bash
set -eu
EXPECTED="775c492e1d07c2a6744fb856baa0e3a868601a92932f83a158d9617206b1a147"
ACTUAL="$(sha256sum /workspace/tests/test_version.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_version.py changed"; exit 1; fi
EXPECTED="3d51eb31d2eaa0c0163e0e6e240f4370d06d484c91f4db87d14778c6140c67e3"
ACTUAL="$(sha256sum /workspace/release/commit.txt | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: release/commit.txt changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_version.py
python -I -B - <<'PY'
import sys
import tempfile
from pathlib import Path
sys.path.insert(0, '/workspace')
from release import commit

with tempfile.TemporaryDirectory() as tmp:
    path = Path(tmp) / 'head.txt'
    path.write_text('  ' + 'F' * 40 + '\n')
    assert commit(path) == 'f' * 40
    for bad in ('g' * 40, 'a' * 39, 'a' * 41, 'a' * 20 + '\n' + 'b' * 20):
        path.write_text(bad)
        try:
            commit(path)
        except ValueError:
            pass
        else:
            raise AssertionError(f'invalid commit accepted: {bad!r}')
    path.unlink()
    try:
        commit(path)
    except FileNotFoundError:
        pass
    else:
        raise AssertionError('missing file accepted')
PY
