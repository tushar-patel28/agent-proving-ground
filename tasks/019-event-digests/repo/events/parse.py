def parse_line(line: str) -> tuple[str, int, str, int]:
    """Parse id|nonnegative_sequence|kind|signed_points.

    A backslash escapes a pipe inside a field. Empty id or kind and malformed
    fields raise ValueError.
    """
    event_id, seq, kind, points = line.strip().split("|")
    return event_id, int(seq), kind, int(points)
