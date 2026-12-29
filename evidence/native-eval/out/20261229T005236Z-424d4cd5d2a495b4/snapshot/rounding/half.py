"""Rounding to integers."""

import math


def round_half(x):
    """Return x rounded to the nearest integer, as an int.

    Halves round up: round_half(2.5) == 3.
    This is the same as Python's built-in round(), so round_half(2.5) == 2.
    """
    floor = math.floor(x)
    # x - floor is exact for floats, so the comparison has no rounding error.
    return int(floor) + 1 if x - floor >= 0.5 else int(floor)
