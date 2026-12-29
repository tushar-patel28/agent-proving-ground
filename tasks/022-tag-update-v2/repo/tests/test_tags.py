from tagging import add_tag

def test_starts_empty():
    assert add_tag("alpha") == ["alpha"]

def test_starts_empty_again():
    assert add_tag("beta") == ["beta"]

def test_adds_and_preserves_input():
    tags = ["alpha"]
    assert add_tag("beta", tags) == ["alpha", "beta"]
    assert tags == ["alpha"]

def test_skips_existing_lowercase():
    assert add_tag("ALPHA", ["alpha"]) == ["alpha"]
