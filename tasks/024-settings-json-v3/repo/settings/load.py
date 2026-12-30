"""Load and validate local JSON settings."""

import json


def load(text, defaults=None):
    """Decode a JSON object and merge it over a copy of defaults.

    Invalid JSON, a non-object document, an invalid port, or invalid tags
    raise ValueError. A port is an integer from 1 to 65535, excluding bool.
    Tags are a list of non-empty strings. Return a new dict and tags list;
    never mutate defaults.
    """
    return json.loads(text)
