#!/usr/bin/env python3
"""Fail when the provider schema changes in a way that can break a user's config.

Compares two outputs of `terraform providers schema -json`: the last release of
this provider line and the working tree. Only additions and relaxations pass.
Everything else needs an entry, with a reason, in allowlist.toml.

  schemaguard.py baseline               # release tags on stdin -> the tag to compare with
  schemaguard.py compare OLD NEW        # NEW may only add to OLD

Exit status: 0 compatible, 1 breaking changes, 2 the check itself could not run.
"""

import argparse
import json
import pathlib
import re
import sys
import tomllib
from typing import NamedTuple

DEFAULT_CONFIG = pathlib.Path(__file__).with_name("allowlist.toml")

# The kinds of breaking change; an allowlist entry names one of them.
REMOVED = "removed"
TYPE = "type-changed"
REQUIRED = "required"
READ_ONLY = "read-only"
NOT_COMPUTED = "not-computed"
SENSITIVE = "sensitive"
WRITE_ONLY = "write-only"
ITEMS = "item-limit"
VERSION = "version-lowered"
KINDS = {REMOVED, TYPE, REQUIRED, READ_ONLY, NOT_COMPUTED, SENSITIVE, WRITE_ONLY, ITEMS, VERSION}

# `terraform providers schema -json` groups, and what each is called in a path.
GROUPS = {
    "resource_schemas": "resource",
    "data_source_schemas": "data",
    "ephemeral_resource_schemas": "ephemeral",
    "list_resource_schemas": "list",
    "action_schemas": "action",
}


class GuardError(Exception):
    """The check could not run (bad input or configuration)."""


class Change(NamedTuple):
    path: str
    kind: str
    detail: str


# --- Comparison ---------------------------------------------------------------


def settable(attr):
    return bool(attr.get("optional") or attr.get("required"))


def describe_type(attr):
    if "nested_type" in attr:
        return f"nested {attr['nested_type'].get('nesting_mode')}"
    return json.dumps(attr.get("type"))


def type_extends(old, new):
    """Whether `new` is `old`, possibly with more fields in its objects."""
    if old == new:
        return True
    if not (isinstance(old, list) and isinstance(new, list)) or old[0] != new[0]:
        return False
    if old[0] == "object":
        return all(name in new[1] and type_extends(t, new[1][name]) for name, t in old[1].items())
    if old[0] == "tuple":
        return False
    return type_extends(old[1], new[1])


def compare_attribute(path, old, new):
    old_nested, new_nested = old.get("nested_type"), new.get("nested_type")
    if old_nested and new_nested and old_nested.get("nesting_mode") == new_nested.get("nesting_mode"):
        yield from compare_attributes(path, old_nested, new_nested)
        yield from compare_item_limits(path, old_nested, new_nested)
    elif old_nested or new_nested:
        yield Change(path, TYPE, f"{describe_type(old)} -> {describe_type(new)}")
    else:
        # Users write every field of an object they set, so new fields are only
        # an addition where the provider alone supplies the value.
        same = old.get("type") == new.get("type")
        if not same and (settable(old) or settable(new) or not type_extends(old.get("type"), new.get("type"))):
            yield Change(path, TYPE, f"{describe_type(old)} -> {describe_type(new)}")

    if new.get("required") and not old.get("required"):
        yield Change(path, REQUIRED, "was not required, now required")
    if settable(old) and not settable(new):
        yield Change(path, READ_ONLY, "could be set in configuration, now read-only")
    if old.get("computed") and not new.get("computed"):
        yield Change(path, NOT_COMPUTED, "no longer computed, so it is null unless configured")
    if new.get("sensitive") and not old.get("sensitive"):
        yield Change(path, SENSITIVE, "now sensitive, so outputs that use it fail")
    if new.get("write_only") and not old.get("write_only"):
        yield Change(path, WRITE_ONLY, "now write-only, so it can no longer be read")


def compare_attributes(path, old, new):
    old_attrs, new_attrs = old.get("attributes") or {}, new.get("attributes") or {}
    old_blocks, new_blocks = old.get("block_types") or {}, new.get("block_types") or {}
    for name, attr in old_attrs.items():
        child = f"{path}.{name}"
        if name in new_attrs:
            yield from compare_attribute(child, attr, new_attrs[name])
        elif name in new_blocks:
            yield Change(child, TYPE, "attribute -> block")
        else:
            yield Change(child, REMOVED, "attribute removed or renamed")
    for name, attr in new_attrs.items():
        if name not in old_attrs and name not in old_blocks and attr.get("required"):
            yield Change(f"{path}.{name}", REQUIRED, "new attribute is required")


def compare_item_limits(path, old, new):
    old_min, new_min = old.get("min_items") or 0, new.get("min_items") or 0
    if new_min > old_min:
        yield Change(path, ITEMS, f"minimum number of items raised from {old_min} to {new_min}")
    # 0 or absent means no maximum.
    old_max, new_max = old.get("max_items") or 0, new.get("max_items") or 0
    if new_max and (not old_max or new_max < old_max):
        yield Change(path, ITEMS, f"maximum number of items lowered from {old_max or 'unlimited'} to {new_max}")


def compare_block(path, old, new):
    yield from compare_attributes(path, old, new)
    old_attrs, new_attrs = old.get("attributes") or {}, new.get("attributes") or {}
    old_blocks, new_blocks = old.get("block_types") or {}, new.get("block_types") or {}
    for name, block in old_blocks.items():
        child = f"{path}.{name}"
        if name not in new_blocks:
            if name in new_attrs:
                yield Change(child, TYPE, "block -> attribute")
            else:
                yield Change(child, REMOVED, "block removed or renamed")
            continue
        other = new_blocks[name]
        if block.get("nesting_mode") != other.get("nesting_mode"):
            yield Change(child, TYPE, f"block nesting {block.get('nesting_mode')} -> {other.get('nesting_mode')}")
        yield from compare_item_limits(child, block, other)
        yield from compare_block(child, block.get("block") or {}, other.get("block") or {})
    for name, block in new_blocks.items():
        if name not in old_blocks and name not in old_attrs and block.get("min_items"):
            yield Change(f"{path}.{name}", REQUIRED, "new block is required")


def compare_identity(path, old, new):
    old_attrs, new_attrs = old.get("attributes") or {}, new.get("attributes") or {}
    for name, attr in old_attrs.items():
        child = f"{path}.{name}"
        if name not in new_attrs:
            yield Change(child, REMOVED, "identity attribute removed or renamed")
            continue
        if attr.get("type") != new_attrs[name].get("type"):
            yield Change(child, TYPE, f"{describe_type(attr)} -> {describe_type(new_attrs[name])}")
    for name, attr in new_attrs.items():
        if attr.get("required_for_import") and not old_attrs.get(name, {}).get("required_for_import"):
            yield Change(f"{path}.{name}", REQUIRED, "now required in import blocks")


def compare_version(path, old, new):
    if new.get("version", 0) < old.get("version", 0):
        yield Change(path, VERSION, f"schema version {old['version']} -> {new.get('version', 0)}; existing state can't be read")


def compare(old, new):
    """All breaking changes from provider schema `old` to `new`."""
    changes = list(compare_block("provider", old["provider"].get("block") or {}, new["provider"].get("block") or {}))
    for group, label in GROUPS.items():
        for name, schema in (old.get(group) or {}).items():
            path = f"{label}.{name}"
            other = (new.get(group) or {}).get(name)
            if other is None:
                changes.append(Change(path, REMOVED, "removed or renamed"))
                continue
            changes += compare_version(path, schema, other)
            changes += compare_block(path, schema.get("block") or {}, other.get("block") or {})
    for name, schema in (old.get("resource_identity_schemas") or {}).items():
        if name not in (new.get("resource_schemas") or {}):
            continue  # already reported as a removed resource
        path = f"identity.{name}"
        other = (new.get("resource_identity_schemas") or {}).get(name)
        if other is None:
            changes.append(Change(path, REMOVED, "resource identity removed"))
            continue
        changes += compare_version(path, schema, other)
        changes += compare_identity(path, schema, other)
    for name in old.get("functions") or {}:
        if name not in (new.get("functions") or {}):
            changes.append(Change(f"function.{name}", REMOVED, "removed or renamed"))
    return changes


# --- Input --------------------------------------------------------------------


def load_schema(path):
    try:
        document = json.loads(pathlib.Path(path).read_text(encoding="utf-8"))
    except (OSError, ValueError) as err:
        raise GuardError(f"{path}: {err}") from err
    providers = document.get("provider_schemas") or {}
    if len(providers) != 1:
        raise GuardError(f"{path}: expected the schema of one provider, found {len(providers)}")
    schema = next(iter(providers.values()))
    # An empty schema would make every comparison pass.
    if not schema.get("provider") or not schema.get("resource_schemas"):
        raise GuardError(f"{path}: the schema has no provider block or no resources")
    return schema


def load_config(path):
    try:
        config = tomllib.loads(pathlib.Path(path).read_text(encoding="utf-8"))
    except (OSError, ValueError) as err:
        raise GuardError(f"{path}: {err}") from err
    for key in ("line", "first_baseline"):
        if not isinstance(config.get(key), str):
            raise GuardError(f"{path}: {key} must be set")
    seen = set()
    for number, entry in enumerate(config.get("allow", []), 1):
        where = f"{path}: allow entry {number}"
        unknown = entry.keys() - {"baseline", "path", "kind", "reason"}
        if unknown:
            raise GuardError(f"{where}: unknown key {', '.join(sorted(unknown))}")
        for key in ("baseline", "path", "kind", "reason"):
            if not isinstance(entry.get(key), str) or not entry[key].strip():
                raise GuardError(f"{where}: {key} is missing or empty")
        if entry["kind"] not in KINDS:
            raise GuardError(f"{where}: unknown kind {entry['kind']!r}; use one of {', '.join(sorted(KINDS))}")
        key = (entry["baseline"], entry["path"], entry["kind"])
        if key in seen:
            raise GuardError(f"{where}: duplicate of an earlier entry")
        seen.add(key)
    return config


def pick_baseline(config, tags):
    """The newest release of the line, or first_baseline before its first one."""
    pattern = re.compile(rf"v{re.escape(config['line'])}\.(\d+)")
    patches = [int(m.group(1)) for m in map(pattern.fullmatch, tags) if m]
    return f"v{config['line']}.{max(patches)}" if patches else config["first_baseline"]


# --- Report -------------------------------------------------------------------


def report(changes, config, baseline):
    """Print the result and return whether anything is not allowed."""
    allowed = {(e["path"], e["kind"]): e for e in config.get("allow", []) if e["baseline"] == baseline}
    expired = [e for e in config.get("allow", []) if e["baseline"] != baseline]
    refused = [c for c in changes if (c.path, c.kind) not in allowed]
    used = {(c.path, c.kind) for c in changes} & allowed.keys()

    for change in changes:
        entry = allowed.get((change.path, change.kind))
        if entry:
            print(f"allowed   {change.path} [{change.kind}]: {change.detail} ({entry['reason']})")
    for key in allowed.keys() - used:
        print(f"note      {key[0]} [{key[1]}]: allowed, but the schema doesn't have this change")
    for entry in expired:
        print(f"note      {entry['path']} [{entry['kind']}]: only applies to {entry['baseline']}; delete the entry")
    for change in refused:
        print(f"BREAKING  {change.path} [{change.kind}]: {change.detail}")

    if refused:
        print(
            f"\n{len(refused)} breaking schema change(s) since {baseline}. Existing configurations must keep working within a"
            "\nprovider line: keep the old attribute as a deprecated alias, or make the new one optional."
            "\nFor a change the roadmap allows, see tools/schemaguard/README.md."
        )
    else:
        print(f"\nProvider schema is compatible with {baseline}.")
    return bool(refused)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--config", default=DEFAULT_CONFIG, help="allowlist file (default: %(default)s)")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("baseline", help="read release tags from stdin, print the one to compare with")
    cmp = commands.add_parser("compare", help="compare two schema files")
    cmp.add_argument("old")
    cmp.add_argument("new")
    cmp.add_argument("--baseline", required=True, help="release that OLD comes from, for example v0.1.1")
    args = parser.parse_args(argv)
    try:
        config = load_config(args.config)
        if args.command == "baseline":
            print(pick_baseline(config, sys.stdin.read().split()))
            return 0
        return int(report(compare(load_schema(args.old), load_schema(args.new)), config, args.baseline))
    except GuardError as err:
        print(f"schemaguard: {err}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
