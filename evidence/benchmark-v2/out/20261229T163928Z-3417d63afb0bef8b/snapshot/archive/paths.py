import posixpath


def safe_join(root: str, member: str) -> str:
    """Join an archive member under an absolute POSIX root.

    A member uses '/' separators. Remove '.' and repeated '/' components.
    Reject absolute members, any '..' component, backslashes, NUL bytes,
    and an empty normalized member.
    """
    if not posixpath.isabs(root) or "\0" in root:
        raise ValueError("Expected an absolute POSIX root")
    if posixpath.isabs(member) or "\\" in member or "\0" in member:
        raise ValueError("Invalid archive member")

    parts = [part for part in member.split("/") if part not in ("", ".")]
    if not parts or ".." in parts:
        raise ValueError("Empty archive member or parent traversal")

    return posixpath.join(posixpath.normpath(root), *parts)
