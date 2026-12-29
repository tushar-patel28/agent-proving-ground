def normalize(tags) -> list[str]:
    """Return unique nonempty tags in first-seen order.

    Trim surrounding whitespace and use Unicode casefolding for both storage
    and duplicate detection. Do not change the input iterable.
    """
    normalized = (tag.strip().casefold() for tag in tags)
    return list(dict.fromkeys(tag for tag in normalized if tag))
