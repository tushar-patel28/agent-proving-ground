from events.parse import parse_line


def latest_by_id(lines) -> dict[str, tuple[str, int, str, int]]:
    """Keep the highest sequence per id; the later input wins a tie."""
    latest = {}
    for line in lines:
        event = parse_line(line)
        old = latest.get(event[0])
        if old is None or event[1] >= old[1]:
            latest[event[0]] = event
    return latest
