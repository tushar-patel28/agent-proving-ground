"""Rounding to integers."""
from math import floor


def round_half(x):
    """Return x rounded to the nearest integer, as an int.

    Halves round up: round_half(2.5) == 3.
    Ties go toward positive infinity: round_half(-2.5) == -2.
    """
    lower = floor(x)
    return lower + 1 if x - lower >= 0.5 else lower
