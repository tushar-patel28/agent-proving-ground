from events.reduce import latest_by_id


def summarize(lines) -> list[tuple[str, int]]:
    """Sum points of retained events by kind and sort by kind."""
    totals = {}
    for _, _, kind, points in latest_by_id(lines).values():
        totals[kind] = totals.get(kind, 0) + points
    return sorted(totals.items())
