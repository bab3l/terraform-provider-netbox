"""Tests for the provider schema guard. Run: python3 -m pytest tools/schemaguard"""

import copy
import json
import pathlib
import sys

import pytest

sys.path.insert(0, str(pathlib.Path(__file__).parent))

import schemaguard  # noqa: E402

OPTIONAL = {"type": "string", "optional": True}
REQUIRED = {"type": "string", "required": True}
COMPUTED = {"type": "string", "computed": True}
OPTIONAL_COMPUTED = {"type": "string", "optional": True, "computed": True}


def provider(attributes=None, blocks=None, version=0, **groups):
    """A provider schema with one resource, netbox_thing."""
    block = {"attributes": attributes or {}, "block_types": blocks or {}}
    schema = {
        "provider": {"version": 0, "block": {"attributes": {"server_url": OPTIONAL}}},
        "resource_schemas": {"netbox_thing": {"version": version, "block": block}},
    }
    schema.update(groups)
    return schema


def found(old, new):
    return [(c.path, c.kind) for c in schemaguard.compare(old, new)]


def attr_change(old, new):
    """Kinds of change found when one attribute goes from `old` to `new`."""
    changes = found(provider({"a": old} if old else {}), provider({"a": new} if new else {}))
    assert all(path == "resource.netbox_thing.a" for path, _ in changes)
    return [kind for _, kind in changes]


def nested(attributes, mode="set", **flags):
    return {"nested_type": {"attributes": attributes, "nesting_mode": mode}, **(flags or {"optional": True})}


def block(attributes, mode="set", **limits):
    return {"nesting_mode": mode, "block": {"attributes": attributes}, **limits}


@pytest.mark.parametrize(
    ("old", "new"),
    [
        (OPTIONAL, OPTIONAL),
        (None, OPTIONAL),
        (None, COMPUTED),
        (None, OPTIONAL_COMPUTED),
        (REQUIRED, OPTIONAL),
        (OPTIONAL, OPTIONAL_COMPUTED),
        (COMPUTED, OPTIONAL_COMPUTED),
        (OPTIONAL, {**OPTIONAL, "deprecated": True, "description": "Use b."}),
        ({**OPTIONAL, "sensitive": True}, OPTIONAL),
        (None, nested({"b": REQUIRED})),
        (nested({"b": OPTIONAL}), nested({"b": OPTIONAL, "c": OPTIONAL})),
    ],
)
def test_additions_and_relaxations_pass(old, new):
    assert attr_change(old, new) == []


@pytest.mark.parametrize(
    ("old", "new", "kinds"),
    [
        (OPTIONAL, None, ["removed"]),
        (COMPUTED, None, ["removed"]),
        (OPTIONAL, {**OPTIONAL, "type": "number"}, ["type-changed"]),
        (OPTIONAL, {**OPTIONAL, "type": ["set", "string"]}, ["type-changed"]),
        (OPTIONAL, nested({"b": OPTIONAL}), ["type-changed"]),
        (nested({"b": OPTIONAL}), nested({"b": OPTIONAL}, mode="list"), ["type-changed"]),
        (OPTIONAL, REQUIRED, ["required"]),
        (None, REQUIRED, ["required"]),
        (OPTIONAL_COMPUTED, REQUIRED, ["required", "not-computed"]),
        (COMPUTED, REQUIRED, ["required", "not-computed"]),
        (OPTIONAL, COMPUTED, ["read-only"]),
        (OPTIONAL_COMPUTED, COMPUTED, ["read-only"]),
        (REQUIRED, COMPUTED, ["read-only"]),
        (OPTIONAL_COMPUTED, OPTIONAL, ["not-computed"]),
        (OPTIONAL, {**OPTIONAL, "sensitive": True}, ["sensitive"]),
        (OPTIONAL, {**OPTIONAL, "write_only": True}, ["write-only"]),
    ],
)
def test_breaking_attribute_changes_fail(old, new, kinds):
    assert attr_change(old, new) == kinds


def test_object_types():
    def objects(fields, **flags):
        return {"type": ["set", ["object", fields]], **flags}

    small, large = {"name": "string"}, {"name": "string", "value": "string"}
    assert attr_change(objects(small, computed=True), objects(large, computed=True)) == []
    assert attr_change(objects(large, computed=True), objects(small, computed=True)) == ["type-changed"]
    # In configuration, every field of an object has to be written.
    assert attr_change(objects(small, optional=True), objects(large, optional=True)) == ["type-changed"]


def test_rename_is_a_removal():
    assert found(provider({"a": OPTIONAL}), provider({"b": OPTIONAL})) == [("resource.netbox_thing.a", "removed")]


def test_nested_attributes_are_compared():
    old = provider({"a": nested({"b": OPTIONAL, "c": OPTIONAL})})
    new = provider({"a": nested({"b": REQUIRED, "d": REQUIRED})})
    assert found(old, new) == [
        ("resource.netbox_thing.a.b", "required"),
        ("resource.netbox_thing.a.c", "removed"),
        ("resource.netbox_thing.a.d", "required"),
    ]


def test_blocks():
    path = "resource.netbox_thing.b"
    base = provider(blocks={"b": block({"x": OPTIONAL})})
    assert found(provider(), base) == []
    assert found(base, provider()) == [(path, "removed")]
    assert found(provider(), provider(blocks={"b": block({}, min_items=1)})) == [(path, "required")]
    assert found(base, provider(blocks={"b": block({"x": OPTIONAL}, mode="list")})) == [(path, "type-changed")]
    assert found(base, provider(blocks={"b": block({"x": REQUIRED})})) == [(path + ".x", "required")]
    assert found(base, provider({"b": OPTIONAL})) == [(path, "type-changed")]
    assert found(provider({"b": OPTIONAL}), base) == [(path, "type-changed")]


def test_block_item_limits():
    def limits(**kwargs):
        return provider(blocks={"b": block({}, **kwargs)})

    changed = [("resource.netbox_thing.b", "item-limit")]
    assert found(limits(), limits(min_items=1)) == changed
    assert found(limits(), limits(max_items=1)) == changed
    assert found(limits(max_items=2), limits(max_items=1)) == changed
    assert found(limits(min_items=1, max_items=1), limits(max_items=2)) == []
    assert found(limits(max_items=1), limits()) == []


def test_whole_objects():
    thing = {"version": 0, "block": {"attributes": {"id": REQUIRED}}}
    old = provider(data_source_schemas={"netbox_thing": thing}, functions={"f": {}})
    assert found(provider(), old) == []
    assert found(old, provider()) == [("data.netbox_thing", "removed"), ("function.f", "removed")]
    new = provider()
    new["resource_schemas"] = {"netbox_other": thing}
    assert found(provider(), new) == [("resource.netbox_thing", "removed")]


def test_provider_configuration():
    new = provider()
    new["provider"] = {"block": {"attributes": {"server_url": REQUIRED}}}
    assert found(provider(), new) == [("provider.server_url", "required")]


def test_schema_version():
    assert found(provider(version=0), provider(version=1)) == []
    assert found(provider(version=1), provider(version=0)) == [("resource.netbox_thing", "version-lowered")]


def test_identity():
    def identity(attributes):
        return provider(resource_identity_schemas={"netbox_thing": {"version": 0, "attributes": attributes}})

    required = {"type": "string", "required_for_import": True}
    optional = {"type": "string", "optional_for_import": True}
    path = "identity.netbox_thing"
    assert found(provider(), identity({"id": required})) == []
    assert found(identity({"id": required}), provider()) == [(path, "removed")]
    assert found(identity({"id": required}), identity({"id": optional, "x": optional})) == []
    assert found(identity({"id": required}), identity({"x": required})) == [(path + ".id", "removed"), (path + ".x", "required")]
    assert found(identity({"id": optional}), identity({"id": {**required, "type": "number"}})) == [
        (path + ".id", "type-changed"),
        (path + ".id", "required"),
    ]


# --- Baseline and allowlist ---------------------------------------------------

ENTRY = {"baseline": "v0.1.1", "path": "resource.netbox_thing.a", "kind": "removed", "reason": "Because."}


def config_file(tmp_path, *entries):
    lines = ['line = "0.2"', 'first_baseline = "v0.1.1"']
    for entry in entries:
        lines.append("[[allow]]")
        lines += [f"{key} = {json.dumps(value)}" for key, value in entry.items()]
    path = tmp_path / "allowlist.toml"
    path.write_text("\n".join(lines))
    return path


def run(tmp_path, old, new, *entries, baseline="v0.1.1"):
    files = []
    for name, schema in (("old", old), ("new", new)):
        files.append(tmp_path / f"{name}.json")
        files[-1].write_text(json.dumps({"provider_schemas": {"registry.terraform.io/bab3l/netbox": schema}}))
    config = config_file(tmp_path, *entries)
    return schemaguard.main(["--config", str(config), "compare", "--baseline", baseline, *map(str, files)])


@pytest.mark.parametrize(
    ("tags", "expected"),
    [
        ([], "v0.1.1"),
        (["v0.1.0", "v0.1.1", "v0.1.2"], "v0.1.1"),
        (["v0.1.1", "v0.2.0"], "v0.2.0"),
        (["v0.2.9", "v0.2.10", "v0.2.2", "v0.3.0", "v0.20.1"], "v0.2.10"),
        (["v0.2.0-rc1"], "v0.1.1"),
    ],
)
def test_baseline(tags, expected):
    assert schemaguard.pick_baseline({"line": "0.2", "first_baseline": "v0.1.1"}, tags) == expected


def test_exit_status(tmp_path, capsys):
    old, new = provider({"a": OPTIONAL}), provider()
    assert run(tmp_path, old, old) == 0
    assert run(tmp_path, old, new) == 1
    assert "BREAKING  resource.netbox_thing.a [removed]" in capsys.readouterr().out


def test_allowlist(tmp_path, capsys):
    old, new = provider({"a": OPTIONAL}), provider()
    assert run(tmp_path, old, new, ENTRY) == 0
    assert "Because." in capsys.readouterr().out
    # Another path or kind is not covered.
    assert run(tmp_path, old, new, {**ENTRY, "path": "resource.netbox_thing.b"}) == 1
    assert run(tmp_path, old, new, {**ENTRY, "kind": "read-only"}) == 1


def test_allowlist_entry_expires_with_its_baseline(tmp_path, capsys):
    old, new = provider({"a": OPTIONAL}), provider()
    assert run(tmp_path, old, new, ENTRY, baseline="v0.2.0") == 1
    assert "delete the entry" in capsys.readouterr().out


def test_unused_entry_is_reported_but_passes(tmp_path, capsys):
    same = provider({"a": OPTIONAL})
    assert run(tmp_path, same, same, ENTRY) == 0
    assert "doesn't have this change" in capsys.readouterr().out


@pytest.mark.parametrize(
    "entries",
    [
        [{k: v for k, v in ENTRY.items() if k != "reason"}],
        [{**ENTRY, "reason": "  "}],
        [{**ENTRY, "kind": "whatever"}],
        [{**ENTRY, "resaon": "typo"}],
        [ENTRY, ENTRY],
    ],
)
def test_invalid_allowlist_is_an_error(tmp_path, entries):
    same = provider({"a": OPTIONAL})
    assert run(tmp_path, same, same, *entries) == 2


def test_empty_schema_is_an_error(tmp_path):
    empty = copy.deepcopy(provider())
    empty["resource_schemas"] = {}
    assert run(tmp_path, empty, provider()) == 2


def test_repository_allowlist_is_valid():
    schemaguard.load_config(schemaguard.DEFAULT_CONFIG)
