"""Compare version strings."""


def compare(a, b):
    """Return -1, 0, or 1 as version a is older than, the same as, or newer than b.

    A version is whole numbers separated by dots, like "1.10.2", optionally
    followed by "-" and a pre-release tag, like "2.0.0-rc1".
    - Numbers compare as numbers: "1.10" is newer than "1.9".
    - Missing numbers count as 0: "1.0" is the same as "1.0.0".
    - A pre-release is older than the same version without one:
      "1.0.0-rc1" is older than "1.0.0".
    - Two pre-releases of the same version compare by their tags as plain
      strings: "1.0.0-alpha" is older than "1.0.0-beta".
    """
    na, pre_a = _parse(a)
    nb, pre_b = _parse(b)
    n = max(len(na), len(nb))
    na += [0] * (n - len(na))
    nb += [0] * (n - len(nb))
    if na != nb:
        return -1 if na < nb else 1
    if pre_a == pre_b:
        return 0
    if pre_a is None:
        return 1
    if pre_b is None:
        return -1
    return -1 if pre_a < pre_b else 1


def _parse(v):
    nums, sep, pre = v.strip().partition("-")
    return [int(x) for x in nums.split(".")], (pre if sep else None)
