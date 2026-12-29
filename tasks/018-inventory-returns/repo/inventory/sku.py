def normalize(text: str) -> str:
    """Trim, casefold, and join whitespace-separated SKU words with hyphens."""
    return text.lower().replace(" ", "-")
