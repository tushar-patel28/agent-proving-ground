from events.parse import parse_line


def latest_by_id(lines) -> dict[str, tuple[str, int, str, int]]:
    """Keep the highest sequence per id; the later input wins a tie."""
    latest = {}
    for line in lines:
        event = parse_line(line)
        event_id, sequence, _, _ = event
        if event_id not in latest or sequence >= latest[event_id][1]:
            latest[event_id] = event
    return latest
