#!/usr/bin/env bash
set -eu
EXPECTED="147d0f656d0f6165b827b648e4839822ad8c05a98bfc0a1a24c27097961ff6f9"
ACTUAL="$(sha256sum /workspace/tests/test_load.py | cut -d' ' -f1)"
if [ "$ACTUAL" != "$EXPECTED" ]; then echo "FAIL: tests/test_load.py changed"; exit 1; fi
cd /workspace
python -I -B -m pytest -q -p no:cacheprovider --noconftest -c /dev/null \
  --rootdir=/workspace -o pythonpath=/workspace tests/test_load.py
python -I -B - <<'PY'
import sys
sys.path.insert(0, '/workspace')
from settings import load

defaults = {'host': 'local', 'port': 4000, 'tags': ['stable']}
result = load('{"port": 8080}', defaults)
assert result == {'host': 'local', 'port': 8080, 'tags': ['stable']}
assert result is not defaults and result['tags'] is not defaults['tags']
result['tags'].append('new')
assert defaults == {'host': 'local', 'port': 4000, 'tags': ['stable']}
assert load('{"tags": []}') == {'tags': []}
for bad in ('{', 'null', '[1]', '{"port": true}', '{"port": 65536}',
            '{"port": -1}', '{"tags": "a"}', '{"tags": ["ok", " "]}'):
    try:
        load(bad)
    except ValueError:
        pass
    else:
        raise AssertionError(f'invalid settings accepted: {bad}')
PY
