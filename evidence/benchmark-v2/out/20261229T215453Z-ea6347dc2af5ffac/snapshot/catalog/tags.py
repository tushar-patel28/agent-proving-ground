def normalize(tags) -> list[str]:
    """Return unique nonempty tags in first-seen order.

    Trim surrounding whitespace and use Unicode casefolding for both storage
    and duplicate detection. Do not change the input iterable.
    """
    result = {}
    for tag in tags:
        norm = tag.strip().casefold()
        if norm:
            result.setdefault(norm, None)
    return list(result)
