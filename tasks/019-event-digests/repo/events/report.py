from events.parse import parse_line


def summarize(lines) -> list[tuple[str, int]]:
    """Sum points of retained events by kind and sort by kind."""
    totals = {}
    for line in lines:
        _, _, kind, points = parse_line(line)
        totals[kind] = totals.get(kind, 0) + points
    return sorted(totals.items())
