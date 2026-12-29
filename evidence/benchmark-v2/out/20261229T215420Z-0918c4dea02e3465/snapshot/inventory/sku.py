def normalize(text: str) -> str:
    """Trim, collapse whitespace, casefold, and join SKU words with hyphens."""
    return "-".join(text.split()).casefold()
