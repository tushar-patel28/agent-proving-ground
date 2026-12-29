def reorder(stock: dict[str, int], threshold: int) -> list[tuple[str, int]]:
    """List SKUs at or below threshold, sorted by quantity then SKU."""
    items = [(sku, qty) for sku, qty in stock.items() if qty <= threshold]
    return sorted(items, key=lambda item: (item[1], item[0]))
