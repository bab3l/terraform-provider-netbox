"""Tests for validate.py that need neither Terraform nor the provider."""

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).parent))

import validate

WARNING = {"severity": "warning", "summary": "Attribute Deprecated", "detail": "Use\nnew.", "range": {"start": {"line": 3}}}
ERROR = {"severity": "error", "summary": "Unsupported argument", "detail": "No."}


def test_markdown_blocks_are_dedented_and_numbered():
    text = "# Title\n\n1. Step:\n\n   ```terraform\n   a = 1\n   b = 2\n   ```\n\n```shell\nls\n```\n\n```hcl\nc = 3\n```\n"
    assert list(validate.markdown_blocks(text)) == [(6, "a = 1\nb = 2\n"), (15, "c = 3\n")]


def test_only_undeclared_references_are_stubbed():
    code = (
        'resource "netbox_site" "a" {\n  name = "netbox_site.b"\n}\n'
        'resource "netbox_vlan" "v" {\n  site = netbox_site.a.id\n  group = netbox_vlan_group.g.id\n'
        "  tenant = data.netbox_tenant.t.id\n}\n"
    )
    stubbed = validate.stub_references(code)
    assert 'name = "netbox_site.b"' in stubbed
    assert "site = netbox_site.a.id" in stubbed
    assert "group = var.undeclared.id" in stubbed
    assert "tenant = var.undeclared.id" in stubbed
    assert stubbed.count('variable "undeclared"') == 1


def test_complete_code_is_left_alone():
    code = 'resource "netbox_site" "a" {\n  name = "a"\n}\n'
    assert validate.stub_references(code) == code


def test_warnings_fail_unless_allowed():
    assert validate.problems([WARNING], 10, False) == [(12, "warning: Attribute Deprecated: Use new.")]
    assert validate.problems([WARNING], 10, True) == []


def test_errors_always_fail():
    assert validate.problems([ERROR], 1, True) == [(1, "error: Unsupported argument: No.")]


def test_the_override_warning_is_ignored():
    override = {"severity": "warning", "summary": validate.OVERRIDE_WARNING, "detail": ""}
    assert validate.problems([override], 1, False) == []


def test_allowlisted_files_exist():
    root = validate.ROOT
    allowed = validate.tomllib.loads(validate.ALLOWLIST.read_text())["warnings"]
    assert [path for path in allowed if not (root / path).is_file()] == []


def test_code_for_the_old_provider_is_skipped(tmp_path):
    guides = tmp_path / "templates" / "guides"
    guides.mkdir(parents=True)
    (guides / "a.md").write_text("```terraform\n# Provider 0.1\na = 1\n```\n\n```terraform\n# Provider 0.2\nb = 1\n```\n")
    assert validate.snippets(tmp_path) == [("templates/guides/a.md", 7, "# Provider 0.2\nb = 1\n")]
