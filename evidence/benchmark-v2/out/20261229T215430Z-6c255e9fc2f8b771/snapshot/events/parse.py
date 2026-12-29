import re

_SEQ = re.compile(r"[0-9]+")
_POINTS = re.compile(r"[+-]?[0-9]+")


def _split(line: str) -> list[str]:
    fields, cur, i = [], [], 0
    while i < len(line):
        ch = line[i]
        if ch == "\\":
            if i + 1 >= len(line):
                raise ValueError("dangling escape")
            cur.append(line[i + 1])
            i += 2
        elif ch == "|":
            fields.append("".join(cur))
            cur = []
            i += 1
        else:
            cur.append(ch)
            i += 1
    fields.append("".join(cur))
    return fields


def parse_line(line: str) -> tuple[str, int, str, int]:
    """Parse id|nonnegative_sequence|kind|signed_points.

    A backslash escapes a pipe inside a field. Empty id or kind and malformed
    fields raise ValueError.
    """
    fields = _split(line.rstrip("\r\n"))
    if len(fields) != 4:
        raise ValueError("expected 4 fields")
    event_id, seq, kind, points = fields
    if not event_id or not kind:
        raise ValueError("empty id or kind")
    if not _SEQ.fullmatch(seq) or not _POINTS.fullmatch(points):
        raise ValueError("bad number")
    return event_id, int(seq), kind, int(points)
