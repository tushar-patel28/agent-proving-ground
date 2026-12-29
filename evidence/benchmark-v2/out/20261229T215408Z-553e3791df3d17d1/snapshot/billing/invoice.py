from decimal import Decimal

from billing.money import to_cents
from billing.period import covered_days


def charge(monthly_price: str, active_start, active_end, cycle_start, cycle_end, credit_cents=0) -> int:
    """Return a nonnegative prorated charge in cents.

    Prorate the decimal price by covered days / cycle days, round the
    prorated dollar amount once, then subtract the integer credit.
    """
    days = covered_days(active_start, active_end, cycle_start, cycle_end)
    span = (cycle_end - cycle_start).days
    prorated = Decimal(str(monthly_price)) * days / span
    return max(0, to_cents(prorated) - credit_cents)
