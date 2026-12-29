from datetime import date


def covered_days(active_start: date, active_end: date, cycle_start: date, cycle_end: date) -> int:
    """Days in the intersection of two half-open date intervals.

    Both intervals must have a positive length; otherwise raise ValueError.
    Intervals that only touch have zero overlap.
    """
    if active_start >= active_end or cycle_start >= cycle_end:
        raise ValueError("invalid interval")
    return max(0, (min(active_end, cycle_end) - max(active_start, cycle_start)).days + 1)
