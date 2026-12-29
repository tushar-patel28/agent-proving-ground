from decimal import Decimal, ROUND_HALF_UP


def to_cents(value) -> int:
    """Round a decimal dollar amount to cents, with halves rounded up."""
    return int((Decimal(str(value)) * 100).quantize(Decimal("1"), rounding=ROUND_HALF_UP))
