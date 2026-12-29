"""Email validation shared by register() and invite()."""

from signup.errors import SignupError


def validate_email(email):
    """Return email trimmed and lower-cased, or raise SignupError.

    Valid: exactly one "@", a non-empty part before it, no spaces, and a
    domain containing a "." that is not its first or last character.
    """
    email = email.strip().lower()
    if email.count("@") != 1 or " " in email:
        raise SignupError(f"invalid address: {email!r}")
    local, domain = email.split("@")
    if not local or "." not in domain or domain.startswith(".") or domain.endswith("."):
        raise SignupError(f"invalid address: {email!r}")
    return email
