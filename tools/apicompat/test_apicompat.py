"""Tests for tools/apicompat/apicompat.py on small synthetic schemas.

Run from the repository root:  python3 -m pytest tools/apicompat
"""

import copy
import importlib.util
import os

_HERE = os.path.dirname(os.path.abspath(__file__))
_spec = importlib.util.spec_from_file_location("apicompat", os.path.join(_HERE, "apicompat.py"))
apicompat = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(apicompat)

REF = "#/components/schemas/"


def schema(version, site_request, site_response, extra_schemas=None, extra_paths=None):
    """A NetBox-like document with create and retrieve operations for prefixes."""
    schemas = {
        "WritablePrefixRequest": site_request,
        "Prefix": site_response,
        "BriefSite": {"type": "object", "properties": {"id": {"type": "integer"}}},
        "BriefSiteRequest": {"type": "object", "properties": {"name": {"type": "string"}}},
        "PaginatedPrefixList": {"type": "object", "properties": {"results": {"type": "array", "items": {"$ref": REF + "Prefix"}}}},
    }
    schemas.update(extra_schemas or {})
    paths = {
        "/api/ipam/prefixes/": {
            "get": {"operationId": "ipam_prefixes_list", "responses": {"200": {"content": {"application/json": {"schema": {"$ref": REF + "PaginatedPrefixList"}}}}}},
            "post": {"operationId": "ipam_prefixes_create",
                     "requestBody": {"content": {"application/json": {"schema": {"$ref": REF + "WritablePrefixRequest"}}}},
                     "responses": {"201": {"content": {"application/json": {"schema": {"$ref": REF + "Prefix"}}}}}},
        },
    }
    paths.update(extra_paths or {})
    return {"info": {"version": version}, "paths": paths, "components": {"schemas": schemas}}


def base_request():
    return {"type": "object", "required": ["prefix"], "properties": {
        "prefix": {"type": "string"},
        "site": {"allOf": [{"$ref": REF + "BriefSiteRequest"}], "nullable": True},
        "status": {"enum": ["active", "reserved", ""], "type": "string"},
    }}


def base_response():
    return {"type": "object", "required": ["id", "prefix"], "properties": {
        "id": {"type": "integer", "readOnly": True},
        "prefix": {"type": "string"},
        "site": {"allOf": [{"$ref": REF + "BriefSite"}], "nullable": True},
        "status": {"type": "object", "properties": {"value": {"enum": ["active", "reserved"], "type": "string"}, "label": {"type": "string"}}},
    }}


CALLS = {"IpamPrefixesCreate": {"internal/resources/prefix_resource.go"},
         "IpamPrefixesList": {"internal/datasources/prefixes_data_source.go"}}


def changes(old, new, calls=CALLS):
    by_file, endpoints = apicompat.compare(old, new, calls)
    flat = sorted((f, sev, op, msg) for f, items in by_file.items() for sev, op, msg in items)
    return flat, endpoints


def test_camel():
    assert apicompat.camel("dcim_devices_list") == "DcimDevicesList"


def test_identical_schemas_report_nothing():
    old = schema("4.1", base_request(), base_response())
    assert changes(old, copy.deepcopy(old)) == ([], [])


def test_removed_and_replaced_fields_are_breaking():
    req, resp = base_request(), base_response()
    del req["properties"]["site"], resp["properties"]["site"]
    req["properties"]["scope_type"] = {"type": "string"}
    req["required"].append("scope_type")
    found, _ = changes(schema("4.1", base_request(), base_response()), schema("4.2", req, resp))
    messages = {(sev, op, msg) for _f, sev, op, msg in found}
    assert ("breaking", "IpamPrefixesCreate", "request field `site` removed") in messages
    assert ("breaking", "IpamPrefixesCreate", "request field `scope_type` added and required") in messages
    assert ("breaking", "IpamPrefixesList", "response field `site` removed") in messages


def test_reference_shapes_are_normalised():
    # NetBox 4.2 writes request references as oneOf(integer, Brief*Request):
    # the same wire format, so nothing is reported.
    req = base_request()
    req["properties"]["site"] = {"oneOf": [{"type": "integer"}, {"$ref": REF + "BriefSiteRequest"}], "nullable": True}
    assert changes(schema("4.1", base_request(), base_response()), schema("4.2", req, base_response())) == ([], [])


def test_bulk_create_body_is_normalised():
    # NetBox 4.4 writes create bodies as oneOf(X, array<X>).
    new = schema("4.4", base_request(), base_response())
    post = new["paths"]["/api/ipam/prefixes/"]["post"]
    post["requestBody"]["content"]["application/json"]["schema"] = {
        "oneOf": [{"$ref": REF + "WritablePrefixRequest"}, {"type": "array", "items": {"$ref": REF + "WritablePrefixRequest"}}]}
    assert changes(schema("4.1", base_request(), base_response()), new) == ([], [])


def test_pattern_or_empty_string_is_normalised():
    # NetBox 4.6 writes some strings as oneOf(string with pattern, empty string).
    req = base_request()
    req["properties"]["prefix"] = {"oneOf": [{"type": "string", "pattern": "^x"}, {"type": "string", "enum": [""]}]}
    assert changes(schema("4.1", base_request(), base_response()), schema("4.6", req, base_response())) == ([], [])


def test_choice_changes():
    req, resp = base_request(), base_response()
    req["properties"]["status"]["enum"] = ["active", "deprecated"]
    resp["properties"]["status"]["properties"]["value"]["enum"] = ["active", "deprecated"]
    found, _ = changes(schema("4.1", base_request(), base_response()), schema("4.2", req, resp))
    messages = {(sev, msg) for _f, sev, _op, msg in found}
    assert ("breaking", "request field `status` choices removed: reserved") in messages
    assert ("additive", "request field `status` choices added: deprecated") in messages


def test_integer_format_change_is_codegen():
    resp = base_response()
    resp["properties"]["id"]["format"] = "int64"
    found, _ = changes(schema("4.6", base_request(), base_response()), schema("4.7", base_request(), resp))
    assert {(sev, msg) for _f, sev, _op, msg in found} == {("codegen", "response field `id` format None -> int64")}


def test_response_field_becoming_nullable_is_breaking():
    resp = base_response()
    resp["properties"]["prefix"]["nullable"] = True
    found, _ = changes(schema("4.1", base_request(), base_response()), schema("4.2", base_request(), resp))
    assert ("breaking", "response field `prefix` can now be null") in {(sev, msg) for _f, sev, _op, msg in found}


def test_type_change_is_breaking():
    resp = base_response()
    resp["properties"]["prefix"] = {"type": "number"}
    found, _ = changes(schema("4.3", base_request(), base_response()), schema("4.4", base_request(), resp))
    assert ("breaking", "response field `prefix` changed from string to number") in {(sev, msg) for _f, sev, _op, msg in found}


def test_removed_operation_and_new_endpoints():
    old = schema("4.1", base_request(), base_response())
    new = copy.deepcopy(old)
    del new["paths"]["/api/ipam/prefixes/"]["post"]
    new["paths"]["/api/dcim/mac-addresses/{id}/"] = {"get": {"operationId": "dcim_mac_addresses_retrieve", "responses": {}}}
    found, endpoints = changes(old, new)
    assert ("internal/resources/prefix_resource.go", "breaking", "IpamPrefixesCreate", "operation removed") in found
    assert endpoints == ["/api/dcim/mac-addresses/"]


def test_unused_operations_are_ignored():
    req = base_request()
    del req["properties"]["site"]
    found, _ = changes(schema("4.1", base_request(), base_response()), schema("4.2", req, base_response()),
                       calls={"IpamPrefixesList": {"x.go"}})
    assert found == []


def test_provider_calls_skips_tests(tmp_path):
    src = tmp_path / "internal"
    src.mkdir()
    (src / "prefix_resource.go").write_text("r.client.IpamAPI.IpamPrefixesCreate(ctx).Execute()\n")
    (src / "prefix_resource_test.go").write_text("client.IpamAPI.IpamPrefixesDestroy(ctx, id)\n")
    assert dict(apicompat.provider_calls(str(src))) == {"IpamPrefixesCreate": {"internal/prefix_resource.go"}}


def test_render_lists_severities_and_endpoints():
    by_file = {"internal/resources/prefix_resource.go": [("breaking", "IpamPrefixesCreate", "request field `site` removed"),
                                                         ("codegen", "IpamPrefixesCreate", "response field `id` format None -> int64")]}
    report = apicompat.render({"info": {"version": "4.1.11"}}, {"info": {"version": "4.2.9"}}, by_file, ["/api/dcim/mac-addresses/"])
    assert report.startswith("# NetBox API impact: 4.1.11 -> 4.2.9")
    assert "| breaking | 1 | 1 |" in report
    assert "### `internal/resources/prefix_resource.go`" in report
    assert "| response field `id` format None -> int64 | 1 |" in report
    assert "- `/api/dcim/mac-addresses/`" in report
