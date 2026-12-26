#!/usr/bin/env python3
"""Give the acceptance tests the API token version that fits the NetBox release.

  create   prints the token to use: a new v2 token on NetBox 4.5 and later, and
           the v1 development token on earlier releases, which have no v2 tokens
  check    run after the tests, with NETBOX_API_TOKEN set to that token: fails
           unless the token has the right version and NetBox has seen it in use

Both read NETBOX_SERVER_URL, and sign in with the v1 development token of
docker-compose.yml. Use them on throwaway instances only. `create` prints only
the token to stdout; messages go to stderr and never contain a token:

  export NETBOX_API_TOKEN="$(python3 tools/acceptance/api_token.py create)"
"""

import argparse
import json
import os
import secrets
import sys
import urllib.error
import urllib.request

DEV_TOKEN = "0123456789abcdef0123456789abcdef01234567"  # throwaway test instance token, not a secret
V2_PREFIX = "nbt_"
V2_SINCE = (4, 5)


def call(method, path, body=None):
    """Call the NetBox API with the development token."""
    request = urllib.request.Request(
        os.environ.get("NETBOX_SERVER_URL", "http://localhost:8000").rstrip("/") + path,
        data=None if body is None else json.dumps(body).encode(),
        method=method,
        headers={"Authorization": "Token " + DEV_TOKEN, "Content-Type": "application/json", "Accept": "application/json"},
    )
    try:
        with urllib.request.urlopen(request, timeout=60) as response:
            return json.load(response)
    except urllib.error.HTTPError as err:
        raise SystemExit(f"{method} {path} failed: {err.code} {err.read().decode(errors='replace')}")
    except urllib.error.URLError as err:
        raise SystemExit(f"{method} {path} failed: {err.reason}")


def log(message):
    print(message, file=sys.stderr)


def netbox_version():
    """The release as NetBox reports it, and whether it has v2 tokens."""
    version = call("GET", "/api/status/")["netbox-version"]
    return version, tuple(int(part) for part in version.split(".")[:2]) >= V2_SINCE


def create():
    version, has_v2 = netbox_version()
    if not has_v2:
        log(f"NetBox {version}: using the v1 development token")
        return DEV_TOKEN
    user = call("GET", "/api/authentication-check/")["id"]
    # NetBox 4.5.10 takes our secret but doesn't return it. 4.7.8 ignores ours,
    # and returns the one it generated.
    secret = secrets.token_hex(20)
    created = call("POST", "/api/users/tokens/", {"user": user, "version": 2, "token": secret, "description": "acceptance tests"})
    if created.get("version") != 2 or not created.get("key"):
        raise SystemExit(f"NetBox {version} did not return a v2 token")
    log(f"NetBox {version}: created a v2 token (ID {created['id']})")
    return f"{V2_PREFIX}{created['key']}.{created.get('token') or secret}"


def check(token):
    version, has_v2 = netbox_version()
    if token.startswith(V2_PREFIX) != has_v2:
        raise SystemExit(f"NetBox {version}: the tests should have used a v{2 if has_v2 else 1} token, but NETBOX_API_TOKEN has another one")
    if not has_v2:
        log(f"NetBox {version}: the tests used a v1 token")
        return
    key = token.removeprefix(V2_PREFIX).split(".")[0]
    # Newest first. Tests can create tokens too, but not hundreds.
    tokens = call("GET", "/api/users/tokens/?limit=500&ordering=-created")["results"]
    found = next((t for t in tokens if t["version"] == 2 and t["key"] == key), None)
    if found is None:
        raise SystemExit(f"NetBox {version} doesn't know the v2 token in NETBOX_API_TOKEN")
    # Only the tests use this token: this script and the container's health check
    # use the v1 one. NetBox updates last_used at most once a minute.
    if not found["last_used"]:
        raise SystemExit(f"NetBox {version}: the v2 token (ID {found['id']}) was never used")
    log(f"NetBox {version}: the tests used the v2 token (ID {found['id']}), created {found['created']}, last used {found['last_used']}")


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("command", choices=["create", "check"])
    if parser.parse_args().command == "create":
        print(create())
    else:
        check(os.environ.get("NETBOX_API_TOKEN", ""))


if __name__ == "__main__":
    main()
