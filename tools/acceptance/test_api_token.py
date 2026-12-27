"""Tests for the acceptance tests' API token. Run: python3 -m pytest tools/acceptance"""

import pathlib
import sys

import pytest

sys.path.insert(0, str(pathlib.Path(__file__).parent))

import api_token  # noqa: E402

KEY, SECRET = "exampleKey12", "example-secret"
V2_TOKEN = f"nbt_{KEY}.{SECRET}"


@pytest.fixture
def netbox(monkeypatch):
    """A fake NetBox: set its version and the last use of its v2 token."""
    state = {"version": "4.7.8", "last_used": None, "created": 0, "returned": SECRET}

    def call(method, path, body=None):
        token = {"id": 7, "version": 2, "key": KEY, "created": "10:00", "last_used": state["last_used"]}
        if path == "/api/status/":
            return {"netbox-version": state["version"]}
        if path == "/api/authentication-check/":
            return {"id": 3}
        if method == "POST":
            assert (path, body["user"], body["version"]) == ("/api/users/tokens/", 3, 2)
            state["created"] += 1
            state["sent"] = body["token"]
            return {**token, "token": state["returned"]}
        return {"results": [{**token, "version": 1, "key": None}, token]}

    monkeypatch.setattr(api_token, "call", call)
    return state


@pytest.mark.parametrize("version", ["4.5.10", "4.7.8-Docker-4.0.0", "4.10.0", "5.0.0"])
def test_new_v2_token(netbox, capsys, version):
    netbox["version"] = version
    assert api_token.create() == V2_TOKEN
    assert netbox["created"] == 1
    output = "".join(capsys.readouterr())
    assert "v2" in output and KEY not in output and SECRET not in output


def test_new_v2_token_that_netbox_does_not_return(netbox):
    netbox.update(version="4.5.10", returned=None)
    assert api_token.create() == f"nbt_{KEY}.{netbox['sent']}"
    assert len(netbox["sent"]) == 40


@pytest.mark.parametrize("version", ["4.2.9", "4.4.10"])
def test_development_token_before_v2(netbox, version):
    netbox["version"] = version
    assert api_token.create() == api_token.DEV_TOKEN
    assert netbox["created"] == 0
    api_token.check(api_token.DEV_TOKEN)


def test_check_accepts_a_used_token(netbox, capsys):
    netbox["last_used"] = "10:30"
    api_token.check(V2_TOKEN)
    output = "".join(capsys.readouterr())
    assert "10:30" in output and KEY not in output and SECRET not in output


@pytest.mark.parametrize(("version", "token", "error"), [
    ("4.7.8", V2_TOKEN, "never used"),
    ("4.7.8", "nbt_otherKey1234.secret", "doesn't know"),
    ("4.7.8", api_token.DEV_TOKEN, "should have used a v2 token"),
    ("4.7.8", "", "should have used a v2 token"),
    ("4.4.10", V2_TOKEN, "should have used a v1 token"),
])
def test_check_rejects(netbox, version, token, error):
    netbox["version"] = version
    with pytest.raises(SystemExit, match=error):
        api_token.check(token)
