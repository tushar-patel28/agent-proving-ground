import re


def parse_line(line: str) -> tuple[str, int, str, int]:
    """Parse id|nonnegative_sequence|kind|signed_points.

    A backslash escapes a pipe inside a field. Empty id or kind and malformed
    fields raise ValueError.
    """
    event_id, seq, kind, points = re.split(r"(?<!\\)\|", line.strip())
    if not event_id.strip() or not kind.strip():
        raise ValueError("Expected a nonempty id and kind")
    if not re.fullmatch(r"[0-9]+", seq) or not re.fullmatch(r"[+-]?[0-9]+", points):
        raise ValueError("Expected a nonnegative sequence and signed integer points")
    return event_id.replace(r"\|", "|"), int(seq), kind.replace(r"\|", "|"), int(points)
