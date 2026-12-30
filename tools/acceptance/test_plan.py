"""Tests for the acceptance test plan. Run: python3 -m pytest tools/acceptance"""

import pathlib
import re
import sys

import pytest

sys.path.insert(0, str(pathlib.Path(__file__).parent))

import plan  # noqa: E402

ROOT = pathlib.Path(__file__).resolve().parents[2]
CONFIG = {
    "supported": ["4.2.9", "4.3.7", "4.7.8"],
    "pull_request": ["4.2", "4.7"],
    "customfields": ["4.7"],
    "plugins": ["4.7"],
    "maintenance_branches": ["release/0.1"],
}


def run(changed=(), **env):
    def compose(branch):
        assert branch == "release/0.1"
        return "image: netboxcommunity/netbox:${NETBOX_VERSION:-v4.1.11}\n"

    standard, customfields, plugins = plan.plan(CONFIG, {"BRANCH": "main", **env}, changed, compose)
    return standard, [(e["branch"], e["netbox"]) for e in customfields], plugins


def on_main(*versions):
    return [("main", v) for v in versions]


def test_pull_request_and_push():
    assert run(["internal/a.go", "docs/index.md"], EVENT="pull_request") == (["4.2.9", "4.7.8"], [], ["4.7.8"])
    assert run(EVENT="push") == (["4.2.9", "4.7.8"], [], ["4.7.8"])


def test_docs_only_pull_request_needs_no_tests():
    assert run(["docs/index.md", "templates/index.md.tmpl", "README.md"], EVENT="pull_request") == ([], [], [])


@pytest.mark.parametrize(
    "paths",
    [
        [],
        ["docs/index.md", "go.mod"],
        ["docs-generator/main.go"],
        [".github/workflows/acceptance.yml"],
        ["docs/a.md"] * plan.MAX_LISTED_FILES,
    ],
)
def test_other_changes_are_tested(paths):
    assert not plan.docs_only(paths)


def test_nightly_runs_every_supported_release():
    assert run(EVENT="schedule", WEEKLY="false") == (["4.2.9", "4.3.7", "4.7.8"], [], ["4.7.8"])


def test_weekly_runs_customfields_on_every_line():
    assert run(EVENT="schedule", WEEKLY="true") == ([], [("main", "4.7.8"), ("release/0.1", "4.1.11")], [])


def test_manual_runs():
    def manual(suite, netbox=""):
        return run(EVENT="workflow_dispatch", SUITE=suite, NETBOX=netbox)

    assert manual("standard") == (["4.2.9", "4.7.8"], [], [])
    assert manual("customfields") == ([], on_main("4.7.8"), [])
    assert manual("plugins") == ([], [], ["4.7.8"])
    assert manual("all", "4.7") == (["4.7.8"], on_main("4.7.8"), ["4.7.8"])
    assert manual("standard", "all") == (["4.2.9", "4.3.7", "4.7.8"], [], [])
    assert manual("standard", "v4.6.1, 4.3 4.3.7") == (["4.6.1", "4.3.7"], [], [])


def test_plugins_need_a_recent_release():
    assert run(EVENT="workflow_dispatch", SUITE="plugins", NETBOX="4.3, 4.6.1, 4.10.0") == ([], [], ["4.6.1", "4.10.0"])


@pytest.mark.parametrize("netbox", ["4.9", "latest", "$(id)"])
def test_unknown_version_is_an_error(netbox):
    with pytest.raises(ValueError, match="unknown NetBox version"):
        run(EVENT="workflow_dispatch", SUITE="standard", NETBOX=netbox)


# --- The repository's own files -----------------------------------------------


def test_repository_versions_are_consistent():
    config = plan.load_config()
    supported = config["supported"]
    assert supported == sorted(supported, key=lambda v: [int(n) for n in v.split(".")])
    all_series = [plan.series(v) for v in supported]
    assert len(set(all_series)) == len(all_series)
    assert set(config["pull_request"]) | set(config["customfields"]) | set(config["plugins"]) <= set(all_series)


def test_provider_supports_the_tested_range():
    text = (ROOT / "internal/netboxversion/version.go").read_text(encoding="utf-8")
    low, high = re.search(r"Supported = Range\{Min: Version\{(\d+, \d+)\}, Max: Version\{(\d+, \d+)\}\}", text).groups()
    supported = plan.load_config()["supported"]
    assert [low.replace(", ", "."), high.replace(", ", ".")] == [plan.series(supported[0]), plan.series(supported[-1])]


def test_workflow_compares_with_the_weekly_schedule():
    text = (ROOT / ".github/workflows/acceptance.yml").read_text(encoding="utf-8")
    weekly = re.search(r'- cron: "([^"]+)" # weekly', text).group(1)
    assert f"github.event.schedule == '{weekly}'" in text


def test_docker_compose_starts_the_newest_supported_release():
    text = (ROOT / "docker-compose.yml").read_text(encoding="utf-8")
    newest = plan.load_config()["supported"][-1]
    assert plan.compose_default(text) == newest
    assert text.count(f":-v{newest}}}") == text.count("netboxcommunity/netbox:$")
    plugins = (ROOT / "docker-compose.plugins.yml").read_text(encoding="utf-8")
    assert set(re.findall(r":-v([\d.]+)}", plugins)) == {newest}
