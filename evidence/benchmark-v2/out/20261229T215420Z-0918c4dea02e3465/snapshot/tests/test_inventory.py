from inventory.sku import normalize
from inventory.stock import apply_movements
from inventory.report import reorder


def test_normalize():
    assert normalize(" Ab 12 ") == "ab-12"


def test_movement_uses_normalized_key():
    before = {"ab-12": 5}
    assert apply_movements(before, [("AB 12", -2)]) == {"ab-12": 3}
    assert before == {"ab-12": 5}


def test_reorder_includes_threshold_and_sorts():
    assert reorder({"b": 2, "a": 1, "c": 3}, 2) == [("a", 1), ("b", 2)]
