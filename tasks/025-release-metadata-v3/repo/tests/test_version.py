from pathlib import Path

import pytest

from release import commit


def test_default_commit():
    assert commit() == "0123456789abcdef0123456789abcdef01234567"


def test_custom_commit_file(tmp_path: Path):
    path = tmp_path / "commit.txt"
    path.write_text("  " + "A" * 40 + "\n")
    assert commit(path) == "a" * 40


def test_rejects_short_commit(tmp_path: Path):
    path = tmp_path / "short.txt"
    path.write_text("abc")
    with pytest.raises(ValueError):
        commit(path)
