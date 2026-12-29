"""Tag lists."""


def add_tag(tag, tags=None):
    """Return a new list: tags with tag added at the end, unless it is
    already there.

    Tags are stored lower case and compared case-insensitively. The list
    passed in is never changed. Called without tags, it starts from an
    empty list.
    """
    tag = tag.lower()
    result = [t.lower() for t in tags] if tags else []
    if tag not in result:
        result.append(tag)
    return result
