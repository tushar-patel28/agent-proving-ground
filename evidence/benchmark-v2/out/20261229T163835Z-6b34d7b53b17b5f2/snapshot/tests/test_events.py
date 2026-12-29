from events.parse import parse_line
from events.reduce import latest_by_id
from events.report import summarize


def test_parse_simple_event():
    assert parse_line("a|1|signup|3") == ("a", 1, "signup", 3)


def test_latest_sequence():
    assert latest_by_id(["a|1|signup|3", "a|2|signup|5"])["a"] == ("a", 2, "signup", 5)


def test_summary_uses_latest_and_sorts():
    lines = ["a|1|signup|3", "b|1|refund|-2", "a|2|signup|5"]
    assert summarize(lines) == [("refund", -2), ("signup", 5)]
