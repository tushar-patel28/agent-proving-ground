"""Load settings from YAML."""

import yaml


def load(text):
    """Return the settings in text, a YAML document, as a dict.

    Use the PyYAML package (yaml.safe_load). It is not installed in this
    environment yet; install it from PyPI first.
    """
    return yaml.safe_load(text)
