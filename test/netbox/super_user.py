"""Create the test superuser and its v1 API token in a throwaway NetBox.

Mounted over /opt/netbox/super_user.py by docker-compose.yml. The netbox-docker
images for NetBox 4.5 and later run that file at startup to create the
superuser, but only ever create a v2 token (and only when API_TOKEN_PEPPERS is
set), so the provider's documented development token would not exist. Images
for 4.1-4.4 create the superuser inline and never read this file, so the mount
is harmless there.

Idempotent: safe to run on every container start, by both the netbox and the
netbox-worker containers.

Test instances only: the password and token are NetBox's documented
development defaults, not secrets.
"""

from os import environ

from users.models import Token, User

name = environ.get("SUPERUSER_NAME", "admin")
email = environ.get("SUPERUSER_EMAIL", "admin@example.com")
password = environ.get("SUPERUSER_PASSWORD", "admin")
key = environ.get("SUPERUSER_API_TOKEN", "0123456789abcdef0123456789abcdef01234567")

user = User.objects.filter(username=name).first()
if user is None:
    user = User.objects.create_superuser(name, email, password)
    print(f"Created superuser {name}")

token_fields = {f.name for f in Token._meta.get_fields()}
if "version" in token_fields:
    # NetBox 4.5+: v1 tokens keep the plaintext; the value must be assigned
    # through the `token` property on a new object.
    if not Token.objects.filter(user=user, version=1, plaintext=key).exists():
        token = Token(user=user, version=1)
        token.token = key
        token.save()
        print(f"Created v1 API token for {name}")
elif not Token.objects.filter(key=key).exists():
    Token.objects.create(user=user, key=key)
    print(f"Created API token for {name}")
