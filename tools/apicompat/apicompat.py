#!/usr/bin/env python3
"""Report how a NetBox API change affects this provider.

Compares two NetBox OpenAPI schemas (as served at /api/schema/?format=json)
and reports changes only for the API operations the provider actually calls,
grouped by the provider source file that calls them. Every change is
classified as:

  breaking  the provider can fail or misbehave against the new release:
            an operation or field it uses was removed, a request field became
            required or changed type, a choice value disappeared, or a
            response field became nullable
  codegen   wire-compatible, but regenerating go-netbox from the new schema
            changes Go types (for example int32 IDs becoming int64). Shape-only
            schema changes (references written as oneOf(integer, Brief*), bulk
            create bodies, pattern-or-empty strings) are normalised away and
            not reported; go-netbox's spec fixes handle them.
  additive  new optional fields and new choice values

New endpoints the provider does not call yet are listed at the end, so the
report also shows what new resources a release makes possible.

Usage:
  apicompat.py OLD.json NEW.json [--source DIR] [--output FILE]

Exit status is 0 whether or not changes were found; the report is the result.
See tools/apicompat/README.md for the workflow around it.
"""

import argparse
import json
import os
import re
import sys
from collections import defaultdict

SEVERITIES = ("breaking", "codegen", "additive")

# Matches calls such as client.DcimAPI.DcimDevicesCreate( in provider code.
_CALL = re.compile(r"\b[A-Z][A-Za-z]*API\.([A-Z][A-Za-z0-9]+)\(")

# Prefixes NetBox's schema uses for variants of one model; stripped so that a
# reference to BriefSiteRequest and one to Site compare as the same kind.
_VARIANT = re.compile(r"(Request|Brief|Nested|Writable|Patched)")


def camel(operation_id: str) -> str:
    """go-netbox method name for an operationId: dcim_devices_list -> DcimDevicesList."""
    return "".join(p[:1].upper() + p[1:] for p in operation_id.split("_") if p)


def _resolve(doc, schema):
    while isinstance(schema, dict) and "$ref" in schema:
        schema = doc["components"]["schemas"][schema["$ref"].rsplit("/", 1)[-1]]
    return schema or {}


def _ref_name(schema):
    """Name of the model a property refers to, looking through allOf/oneOf/anyOf."""
    if "$ref" in schema:
        return schema["$ref"].rsplit("/", 1)[-1]
    for key in ("allOf", "oneOf", "anyOf"):
        for sub in schema.get(key, []):
            name = _ref_name(sub)
            if name:
                return name
    return None


def _choices(doc, schema):
    """Allowed values of an enum, or of a NetBox choice object {value, label}."""
    if "enum" in schema:
        return tuple(sorted(str(v) for v in schema["enum"] if v not in (None, "")))
    if schema.get("type") == "object" and "value" in schema.get("properties", {}):
        value = _resolve(doc, schema["properties"]["value"])
        if "enum" in value:
            return tuple(sorted(str(v) for v in value["enum"] if v not in (None, "")))
    return None


def signature(doc, prop):
    """A comparable summary of one property schema.

    Normalises the ways NetBox's schema writes the same wire format:
    a related object as X, allOf(X) or oneOf(integer, X) (4.2+), and a string
    as oneOf(string-with-pattern, empty-string) (4.6+).
    """
    nullable = bool(prop.get("nullable"))
    read_only = bool(prop.get("readOnly"))
    ref = _ref_name(prop)
    if ref:
        target = _resolve(doc, {"$ref": "#/components/schemas/" + ref})
        choices = _choices(doc, target)
        if choices is None:
            return {"type": "ref", "kind": _VARIANT.sub("", ref), "format": None, "choices": None,
                    "nullable": nullable or bool(target.get("nullable")), "read_only": read_only}
        return {"type": "choice", "kind": None, "format": None, "choices": choices,
                "nullable": nullable or bool(target.get("nullable")), "read_only": read_only}

    schema = _resolve(doc, prop)
    variants = schema.get("oneOf") or schema.get("anyOf")
    if variants and all(_resolve(doc, v).get("type") == "string" for v in variants):
        schema = {"type": "string", "nullable": schema.get("nullable")}
    kind = schema.get("type")
    fmt = schema.get("format")
    if kind == "array":
        items = schema.get("items", {})
        item_ref = _ref_name(items)
        kind = "array<%s>" % (_VARIANT.sub("", item_ref) if item_ref else _resolve(doc, items).get("type"))
    choices = _choices(doc, schema)
    if choices is not None:
        kind = "choice"
    return {"type": kind, "kind": None, "format": fmt, "choices": choices,
            "nullable": nullable or bool(schema.get("nullable")),
            "read_only": read_only or bool(schema.get("readOnly"))}


def fields(doc, schema):
    """(properties -> signature, required names) of an object schema, allOf merged."""
    if schema is None:
        return {}, set()
    schema = _resolve(doc, schema)
    props, required = {}, set(schema.get("required", []))
    for part in schema.get("allOf", []):
        part = _resolve(doc, part)
        props.update(part.get("properties", {}))
        required |= set(part.get("required", []))
    props.update(schema.get("properties", {}))
    return {name: signature(doc, p) for name, p in props.items()}, required


def operations(doc):
    """go-netbox method name -> {method, path, request, response} for every operation."""
    out = {}
    for path, item in doc.get("paths", {}).items():
        for method, op in item.items():
            if not isinstance(op, dict) or "operationId" not in op:
                continue
            body = op.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema")
            # NetBox 4.4+ writes create bodies as oneOf(X, array<X>) for bulk
            # creation; the provider sends X.
            if body and "oneOf" in body and any(v.get("type") == "array" for v in body["oneOf"]):
                body = next(v for v in body["oneOf"] if v.get("type") != "array")
            response = None
            for code in ("200", "201"):
                content = op.get("responses", {}).get(code, {}).get("content", {}).get("application/json", {})
                if "schema" in content:
                    response = content["schema"]
                    break
            if response is not None:
                resolved = _resolve(doc, response)
                if "results" in resolved.get("properties", {}):  # paginated list
                    response = resolved["properties"]["results"].get("items")
            out[camel(op["operationId"])] = {"method": method.upper(), "path": path,
                                             "request": body, "response": response}
    return out


def provider_calls(source_dir):
    """go-netbox method name -> provider files (relative paths) that call it, tests excluded."""
    calls = defaultdict(set)
    for root, _dirs, files in os.walk(source_dir):
        for name in files:
            if not name.endswith(".go") or name.endswith("_test.go"):
                continue
            path = os.path.join(root, name)
            with open(path, encoding="utf-8") as f:
                for match in _CALL.finditer(f.read()):
                    calls[match.group(1)].add(os.path.relpath(path, os.path.dirname(source_dir)))
    return calls


def _compare_fields(where, old, new, changes, is_request):
    old_props, old_req = old
    new_props, new_req = new
    for name in sorted(old_props.keys() - new_props.keys()):
        if is_request and old_props[name]["read_only"]:
            continue
        changes.append(("breaking", f"{where} field `{name}` removed"))
    for name in sorted(new_props.keys() - old_props.keys()):
        if is_request and name in new_req:
            changes.append(("breaking", f"{where} field `{name}` added and required"))
        elif not new_props[name]["read_only"] or not is_request:
            changes.append(("additive", f"{where} field `{name}` added"))
    for name in sorted(old_props.keys() & new_props.keys()):
        a, b = old_props[name], new_props[name]
        if is_request and name in new_req and name not in old_req:
            changes.append(("breaking", f"{where} field `{name}` is now required"))
        if (a["type"], a["kind"]) != (b["type"], b["kind"]):
            def show(s):
                return (s["type"] or "any") + (f" ({s['kind']})" if s["kind"] else "")
            changes.append(("breaking", f"{where} field `{name}` changed from {show(a)} to {show(b)}"))
        elif a["format"] != b["format"]:
            changes.append(("codegen", f"{where} field `{name}` format {a['format']} -> {b['format']}"))
        if a["choices"] is not None and b["choices"] is not None:
            gone = sorted(set(a["choices"]) - set(b["choices"]))
            added = sorted(set(b["choices"]) - set(a["choices"]))
            if gone:
                changes.append(("breaking", f"{where} field `{name}` choices removed: {', '.join(gone)}"))
            if added:
                changes.append(("additive", f"{where} field `{name}` choices added: {', '.join(added)}"))
        if not is_request and b["nullable"] and not a["nullable"]:
            changes.append(("breaking", f"{where} field `{name}` can now be null"))
        if is_request and a["nullable"] and not b["nullable"]:
            changes.append(("breaking", f"{where} field `{name}` can no longer be null"))


def compare(old_doc, new_doc, calls):
    """Changes per provider file: {file: [(severity, operation, message)]}, plus new operations."""
    old_ops, new_ops = operations(old_doc), operations(new_doc)
    by_file = defaultdict(list)
    for op_name in sorted(calls):
        if op_name not in old_ops:
            continue  # not an operation of the old schema (e.g. a helper with an API-like name)
        changes = []
        if op_name not in new_ops:
            changes.append(("breaking", "operation removed"))
        else:
            old, new = old_ops[op_name], new_ops[op_name]
            if (old["request"] is None) != (new["request"] is None):
                changes.append(("breaking", "request body added or removed"))
            elif old["request"] is not None:
                _compare_fields("request", fields(old_doc, old["request"]), fields(new_doc, new["request"]), changes, True)
            if old["response"] is not None and new["response"] is not None:
                _compare_fields("response", fields(old_doc, old["response"]), fields(new_doc, new["response"]), changes, False)
        for severity, message in changes:
            for path in sorted(calls[op_name]):
                by_file[path].append((severity, op_name, message))
    new_endpoints = sorted({re.sub(r"/\{[^}]+\}.*", "/", new_ops[n]["path"])
                            for n in new_ops.keys() - old_ops.keys() if n not in calls})
    return by_file, new_endpoints


def render(old_doc, new_doc, by_file, new_endpoints):
    old_v = old_doc.get("info", {}).get("version", "old")
    new_v = new_doc.get("info", {}).get("version", "new")
    counts = {s: sum(1 for items in by_file.values() for i in items if i[0] == s) for s in SEVERITIES}
    lines = [f"# NetBox API impact: {old_v} -> {new_v}", "",
             "Changes to API operations the provider calls, grouped by the provider file that calls them.", "",
             "| Severity | Changes | Files |", "|---|---|---|"]
    for s in SEVERITIES:
        files = sum(1 for items in by_file.values() if any(i[0] == s for i in items))
        lines.append(f"| {s} | {counts[s]} | {files} |")
    for s in ("breaking", "additive"):
        affected = {f: [i for i in items if i[0] == s] for f, items in sorted(by_file.items())}
        affected = {f: items for f, items in affected.items() if items}
        if not affected:
            continue
        lines += ["", f"## {s.capitalize()}"]
        for path, items in affected.items():
            lines += ["", f"### `{path}`"]
            seen = set()
            for _sev, op, message in items:
                if (op, message) not in seen:
                    seen.add((op, message))
                    lines.append(f"- `{op}`: {message}")
    # Codegen changes repeat across hundreds of operations (every ID, for
    # example), so they are listed once each with the number of operations.
    codegen = defaultdict(set)
    for items in by_file.values():
        for sev, op, message in items:
            if sev == "codegen":
                codegen[message].add(op)
    if codegen:
        lines += ["", "## Codegen", "", "| Change | Operations |", "|---|---|"]
        for message, ops in sorted(codegen.items(), key=lambda kv: (-len(kv[1]), kv[0])):
            lines.append(f"| {message} | {len(ops)} |")
    lines += ["", "## New endpoints the provider does not call", ""]
    lines += [f"- `{p}`" for p in new_endpoints] or ["None."]
    return "\n".join(lines) + "\n"


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("old", help="schema of the NetBox release the provider supports (JSON)")
    parser.add_argument("new", help="schema of the release to assess (JSON)")
    parser.add_argument("--source", default=os.path.join(os.path.dirname(__file__), "..", "..", "internal"),
                        help="provider Go source to scan for API calls (default: internal/)")
    parser.add_argument("--output", help="write the Markdown report here instead of stdout")
    args = parser.parse_args(argv)
    with open(args.old) as f:
        old_doc = json.load(f)
    with open(args.new) as f:
        new_doc = json.load(f)
    calls = provider_calls(os.path.abspath(args.source))
    if not calls:
        parser.error(f"no go-netbox API calls found under {args.source}")
    report = render(old_doc, new_doc, *compare(old_doc, new_doc, calls))
    if args.output:
        with open(args.output, "w") as f:
            f.write(report)
    else:
        sys.stdout.write(report)
    return 0


if __name__ == "__main__":
    sys.exit(main())
