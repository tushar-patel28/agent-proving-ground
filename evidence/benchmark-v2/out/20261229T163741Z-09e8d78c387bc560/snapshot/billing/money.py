from decimal import Decimal, ROUND_HALF_UP


def to_cents(value) -> int:
    """Round a decimal dollar amount to cents, with halves away from zero."""
    return int((Decimal(value) * 100).to_integral_value(rounding=ROUND_HALF_UP))
