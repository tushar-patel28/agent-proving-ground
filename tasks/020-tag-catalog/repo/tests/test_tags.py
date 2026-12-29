from catalog.tags import normalize


def test_basic_case_and_spacing():
    assert normalize([" Red ", "red", "Blue"]) == ["red", "blue"]


def test_order_and_no_mutation():
    tags = ["a", "B", "a"]
    assert normalize(tags) == ["a", "b"]
    assert tags == ["a", "B", "a"]
