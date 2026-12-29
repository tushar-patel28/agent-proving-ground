"""Sign-ups and invitations."""

from signup.errors import SignupError
from signup.validate import validate_email


def register(email, name):
    """Return a new account {"email": ..., "name": ...}.

    email is trimmed and lower-cased, and must be a valid address: exactly
    one "@", a non-empty part before it, no spaces, and a domain after it
    that contains a "." which is not its first or last character.
    Otherwise SignupError is raised. name is trimmed.
    """
    email = validate_email(email)
    return {"email": email, "name": name.strip()}


def invite(inviter, email):
    """Return an invitation {"from": ..., "to": ...} from inviter (an account)
    to email. email is trimmed, lower-cased, and checked as for register();
    inviting yourself also raises SignupError."""
    email = validate_email(email)
    if email == inviter["email"]:
        raise SignupError("cannot invite yourself")
    return {"from": inviter["email"], "to": email}
