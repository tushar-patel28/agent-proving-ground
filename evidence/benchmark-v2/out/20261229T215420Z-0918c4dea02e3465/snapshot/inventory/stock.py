from inventory.sku import normalize


def apply_movements(stock: dict[str, int], movements) -> dict[str, int]:
    """Return new canonical stock after (raw_sku, delta) movements.

    The input mapping is already keyed by canonical SKUs and must not change.
    Raise ValueError if any step would make a quantity negative.
    """
    result = dict(stock)
    for raw_sku, delta in movements:
        sku = normalize(raw_sku)
        result[sku] = result.get(sku, 0) + delta
        if result[sku] < 0:
            raise ValueError("negative stock")
    return result
