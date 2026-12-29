"""Email validation for sign-ups and invitations."""


class SignupError(ValueError):
    """Raised for an address that cannot be used."""


def validate_email(email):
    """Return the trimmed, lower-cased address or raise SignupError."""
    email = email.strip().lower()
    if email.count("@") != 1 or " " in email:
        raise SignupError(f"invalid address: {email!r}")
    local, domain = email.split("@")
    if not local or "." not in domain or domain.startswith(".") or domain.endswith("."):
        raise SignupError(f"invalid address: {email!r}")
    return email
