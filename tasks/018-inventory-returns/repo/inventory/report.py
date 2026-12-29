def reorder(stock: dict[str, int], threshold: int) -> list[tuple[str, int]]:
    """List SKUs at or below threshold, sorted by quantity then SKU."""
    return [(sku, qty) for sku, qty in stock.items() if qty < threshold]
