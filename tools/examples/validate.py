#!/usr/bin/env python3
"""Run `terraform validate` on every example and on the Terraform code in the guides.

    tools/examples/validate.py                    # build the provider, check everything
    tools/examples/validate.py --provider BINARY  # use an existing build
    tools/examples/validate.py netbox_prefix      # only paths that contain this text

Each .tf file under examples/ and each ```terraform or ```hcl block in the
Markdown sources is checked as a configuration of its own. No NetBox is needed.

Errors and warnings both fail the check, so an example can't use a deprecated
attribute, unless allowlist.toml lists the file with a reason. Blocks in Markdown
that start with the comment "# Provider 0.1" show old code and are skipped.
"""

import argparse
import json
import os
import re
import subprocess
import sys
import tempfile
import textwrap
import tomllib
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
ALLOWLIST = Path(__file__).with_name("allowlist.toml")
MARKDOWN = ("README.md", "templates/**/*.md", "templates/**/*.tmpl")

REQUIRED_PROVIDERS = """\
terraform {
  required_providers {
    netbox = {
      source = "bab3l/netbox"
    }
  }
}
"""

# Terraform reports this for every command that uses a local provider build.
OVERRIDE_WARNING = "Provider development overrides are in effect"

OLD_CODE = "# Provider 0.1\n"
FENCE = re.compile(r"^(?P<indent>[ \t]*)```(?:terraform|hcl)[ \t]*\n(?P<code>.*?)^(?P=indent)```[ \t]*$", re.M | re.S)
DECLARED = re.compile(r'^\s*(resource|data)\s+"(netbox_\w+)"\s+"([\w-]+)"', re.M)
REFERENCE = re.compile(r"(?<![\w.\"-])(data\.)?(netbox_\w+)\.([\w-]+)")


def markdown_blocks(text):
    """Yield (line number of the first line of code, code) for each Terraform block."""
    for match in FENCE.finditer(text):
        yield text.count("\n", 0, match.start("code")) + 1, textwrap.dedent(match["code"])


def stub_references(code):
    """Replace references to objects the code doesn't declare by a variable.

    Guides show fragments, such as a prefix without the site it refers to. An
    undeclared reference would stop Terraform from checking the rest. The value
    of a variable is unknown during validation, so everything else is checked.
    """
    declared = {("data." if kind == "data" else "", type_, name) for kind, type_, name in DECLARED.findall(code)}

    def replace(match):
        if (match[1] or "", match[2], match[3]) in declared:
            return match[0]
        return "var.undeclared"

    stubbed = REFERENCE.sub(replace, code)
    if stubbed != code:
        stubbed += '\nvariable "undeclared" {\n  type = any\n}\n'
    return stubbed


def snippets(root):
    """Return (path, first line, code) of everything to check."""
    found = [(p.relative_to(root).as_posix(), 1, p.read_text()) for p in sorted((root / "examples").rglob("*.tf"))]
    for pattern in MARKDOWN:
        for path in sorted(root.glob(pattern)):
            for line, code in markdown_blocks(path.read_text()):
                if code.startswith(OLD_CODE):
                    continue
                found.append((path.relative_to(root).as_posix(), line, stub_references(code)))
    return found


def problems(diagnostics, first_line, warnings_allowed):
    """Return the lines to print for a snippet's diagnostics."""
    result = []
    for diag in diagnostics:
        if diag["summary"] == OVERRIDE_WARNING or (diag["severity"] == "warning" and warnings_allowed):
            continue
        line = diag.get("range", {}).get("start", {}).get("line", 1) + first_line - 1
        detail = " ".join(diag.get("detail", "").split())
        result.append((line, f"{diag['severity']}: {diag['summary']}: {detail}"))
    return result


def validate(code, env):
    """Run terraform validate on the code and return its diagnostics."""
    with tempfile.TemporaryDirectory() as directory:
        Path(directory, "main.tf").write_text(code)
        if "required_providers" not in code:
            Path(directory, "providers.tf").write_text(REQUIRED_PROVIDERS)
        run = subprocess.run(
            ["terraform", "validate", "-json"], cwd=directory, env=env, capture_output=True, text=True, timeout=120
        )
    try:
        return json.loads(run.stdout)["diagnostics"]
    except (ValueError, KeyError):
        return [{"severity": "error", "summary": "terraform validate failed", "detail": run.stdout + run.stderr}]


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("filter", nargs="?", default="", help="only check paths that contain this text")
    parser.add_argument("--provider", type=Path, help="provider binary to use instead of building one")
    parser.add_argument("--jobs", type=int, default=(os.cpu_count() or 2) + 2)
    args = parser.parse_args()

    allowed = tomllib.loads(ALLOWLIST.read_text()).get("warnings", {})
    todo = [s for s in snippets(ROOT) if args.filter in s[0]]
    if not todo:
        sys.exit(f"nothing to check matches {args.filter!r}")
    if unknown := set(allowed) - {path for path, _, _ in snippets(ROOT)}:
        sys.exit(f"{ALLOWLIST.name} lists files that don't exist: {', '.join(sorted(unknown))}")

    # Inside the repository because Go may run in a container that only sees it;
    # build/ is ignored by git.
    (ROOT / "build").mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=ROOT / "build", prefix="examples.") as work:
        binary = Path(work, "terraform-provider-netbox")
        if args.provider:
            binary.symlink_to(args.provider.resolve(strict=True))
        else:
            subprocess.run(["go", "build", "-o", str(binary), "."], cwd=ROOT, check=True)
        config = Path(work, "terraformrc")
        config.write_text(
            f'provider_installation {{\n  dev_overrides {{\n    "bab3l/netbox" = "{work}"\n  }}\n  direct {{}}\n}}\n'
        )
        env = {**os.environ, "TF_CLI_CONFIG_FILE": str(config), "CHECKPOINT_DISABLE": "1"}
        with ThreadPoolExecutor(args.jobs) as pool:
            results = list(pool.map(lambda s: validate(s[2], env), todo))

    failed = 0
    for (path, first_line, _), diagnostics in zip(todo, results):
        found = problems(diagnostics, first_line, path in allowed)
        failed += bool(found)
        for line, message in found:
            print(f"{path}:{line}: {message}")
    print(f"{len(todo)} configurations checked, {failed} with problems")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
