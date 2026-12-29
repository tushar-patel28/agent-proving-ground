import posixpath


def safe_join(root: str, member: str) -> str:
    """Join an archive member under an absolute POSIX root.

    A member uses '/' separators. Remove '.' and repeated '/' components.
    Reject absolute members, any '..' component, backslashes, NUL bytes,
    and an empty normalized member.
    """
    if "\x00" in member or "\\" in member:
        raise ValueError("invalid character in member")
    if member.startswith("/"):
        raise ValueError("absolute member")
    parts = member.split("/")
    if any(p == ".." for p in parts):
        raise ValueError("parent traversal in member")
    parts = [p for p in parts if p not in ("", ".")]
    if not parts:
        raise ValueError("empty member")
    return posixpath.join(posixpath.normpath(root), *parts)
