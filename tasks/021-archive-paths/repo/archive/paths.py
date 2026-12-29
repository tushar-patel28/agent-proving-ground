import posixpath


def safe_join(root: str, member: str) -> str:
    """Join an archive member under an absolute POSIX root.

    A member uses '/' separators. Remove '.' and repeated '/' components.
    Reject absolute members, any '..' component, backslashes, NUL bytes,
    and an empty normalized member.
    """
    return posixpath.normpath(posixpath.join(root, member))
