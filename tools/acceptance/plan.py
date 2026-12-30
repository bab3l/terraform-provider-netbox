#!/usr/bin/env python3
"""Decide which acceptance suites a workflow run needs, on which NetBox releases.

Used by .github/workflows/acceptance.yml. The releases are listed once, in
netbox-versions.json: `supported` has the patch release to test of every
supported series, and the other lists refer to series.

Reads the run from environment variables and prints `standard=`,
`customfields=` and `plugins=` lines for $GITHUB_OUTPUT, each a JSON list (empty
when the suite isn't needed): NetBox versions for the standard and the plugin
suite, and branch and version for the custom-field suite. The input is:

  EVENT          github.event_name
  BRANCH         github.ref_name
  WEEKLY         "true" when the weekly schedule started the run
  CHANGED_FILES  pull requests: file listing the changed paths, one per line
  SUITE          manual runs: standard, customfields, plugins or all
  NETBOX         manual runs: "all", or series and versions ("4.5, 4.6.9");
                 empty for the suite's usual releases
"""

import json
import os
import pathlib
import re
import subprocess
import sys

CONFIG = pathlib.Path(__file__).with_name("netbox-versions.json")

OLDEST_FOR_PLUGINS = (4, 5)

# GitHub's API lists at most this many changed files of a pull request.
MAX_LISTED_FILES = 3000


def load_config(path=CONFIG):
    return json.loads(path.read_text(encoding="utf-8"))


def series(version):
    return ".".join(version.split(".")[:2])


def resolve(config, wanted):
    """Turn series ("4.5") into the patch release to test; keep full versions."""
    patches = {series(v): v for v in config["supported"]}
    versions = []
    for item in wanted:
        if item in patches:
            item = patches[item]
        elif not re.fullmatch(r"\d+\.\d+\.\d+(-\w+)?", item):
            raise ValueError(f"unknown NetBox version {item!r}: use one of {', '.join(patches)}, or a full version such as 4.6.9")
        if item not in versions:
            versions.append(item)
    return versions


def requested(config, text, default):
    items = [item.removeprefix("v") for item in re.split(r"[\s,]+", text) if item]
    if items == ["all"]:
        return list(config["supported"])
    return resolve(config, items or default)


def docs_only(paths):
    """Whether a change can't affect the acceptance tests. Unsure means no."""
    if not paths or len(paths) >= MAX_LISTED_FILES:
        return False
    return all(p.startswith(("docs/", "templates/")) or p.endswith(".md") or p == "LICENSE.MPL2" for p in paths)


def compose_default(text):
    """The NetBox version a docker-compose.yml starts by default."""
    match = re.search(r"netboxcommunity/netbox:\$\{NETBOX_VERSION:-v([\d.]+)\}", text)
    if not match:
        raise ValueError("no default NetBox version in docker-compose.yml")
    return match.group(1)


def branch_compose(branch):
    repo = os.environ["GITHUB_REPOSITORY"]
    command = ["gh", "api", "-H", "Accept: application/vnd.github.raw", f"repos/{repo}/contents/docker-compose.yml?ref={branch}"]
    return subprocess.run(command, check=True, capture_output=True, text=True).stdout


def plan(config, env, changed=(), read_compose=branch_compose):
    """Return the matrix values of the three suites."""

    def on_branch(versions):
        return [{"branch": env["BRANCH"], "netbox": v} for v in versions]

    def for_plugins(versions):
        # The plugins don't support older releases.
        return [v for v in versions if tuple(map(int, series(v).split("."))) >= OLDEST_FOR_PLUGINS]

    pull_request = resolve(config, config["pull_request"])
    customfields = resolve(config, config["customfields"])
    plugins = resolve(config, config["plugins"])
    event = env["EVENT"]
    if event == "pull_request":
        return ([], [], []) if docs_only(changed) else (pull_request, [], plugins)
    if event == "push":
        return pull_request, [], plugins
    if event == "schedule":
        if env.get("WEEKLY") != "true":
            return list(config["supported"]), [], plugins
        # Scheduled runs only ever start from main, so the weekly run covers the
        # maintained older lines too, each with its own tests and NetBox release.
        older = [{"branch": b, "netbox": compose_default(read_compose(b))} for b in config["maintenance_branches"]]
        return [], on_branch(customfields) + older, []
    if event == "workflow_dispatch":
        suite, netbox = env.get("SUITE") or "standard", env.get("NETBOX", "")
        return (
            requested(config, netbox, pull_request) if suite in ("standard", "all") else [],
            on_branch(requested(config, netbox, customfields)) if suite in ("customfields", "all") else [],
            for_plugins(requested(config, netbox, plugins)) if suite in ("plugins", "all") else [],
        )
    raise ValueError(f"unexpected event {event!r}")


def main():
    changed = []
    if os.environ.get("CHANGED_FILES"):
        changed = pathlib.Path(os.environ["CHANGED_FILES"]).read_text(encoding="utf-8").splitlines()
    try:
        standard, customfields, plugins = plan(load_config(), os.environ, changed)
    except ValueError as err:
        print(f"::error::{err}")
        return 1
    print(f"standard={json.dumps(standard)}")
    print(f"customfields={json.dumps(customfields)}")
    print(f"plugins={json.dumps(plugins)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
