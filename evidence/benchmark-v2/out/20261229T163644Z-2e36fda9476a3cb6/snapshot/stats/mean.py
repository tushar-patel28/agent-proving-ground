"""Averages."""


def average(xs):
    """Return the mean as a float, rounded for lists of three or more numbers.

    Pairs retain their fractional mean. Longer lists round to the nearest
    integer, with ties going to the even integer. Empty lists raise ValueError.
    """
    if not xs:
        raise ValueError("average of an empty list")
    mean = sum(xs) / len(xs)
    return round(mean, 0) if len(xs) > 2 else mean
