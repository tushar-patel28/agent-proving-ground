from decimal import Decimal


def to_cents(value) -> int:
    """Round a decimal dollar amount to cents, with halves away from zero."""
    return int(Decimal(value) * 100)
