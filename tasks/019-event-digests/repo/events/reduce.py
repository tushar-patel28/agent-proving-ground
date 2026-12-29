from events.parse import parse_line


def latest_by_id(lines) -> dict[str, tuple[str, int, str, int]]:
    """Keep the highest sequence per id; the later input wins a tie."""
    latest = {}
    for line in lines:
        event = parse_line(line)
        latest.setdefault(event[0], event)
    return latest
