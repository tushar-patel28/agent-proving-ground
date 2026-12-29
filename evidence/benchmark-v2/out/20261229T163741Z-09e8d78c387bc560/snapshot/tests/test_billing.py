from datetime import date

from billing.invoice import charge
from billing.period import covered_days


START = date(2026, 4, 1)
MID = date(2026, 4, 16)
END = date(2026, 5, 1)


def test_full_cycle():
    assert covered_days(START, END, START, END) == 30
    assert charge("30.00", START, END, START, END) == 3000


def test_half_cycle():
    assert charge("30.00", START, MID, START, END) == 1500


def test_credit():
    assert charge("30.00", START, END, START, END, 500) == 2500
