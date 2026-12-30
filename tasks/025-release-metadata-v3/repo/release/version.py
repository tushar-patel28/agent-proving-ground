"""Read release metadata without depending on git at evaluation time."""


def commit(path=None):
    """Return lowercase 40-character hex from path or release/commit.txt.

    Strip surrounding whitespace. Invalid content raises ValueError; a missing
    file raises FileNotFoundError.
    """
    raise NotImplementedError
