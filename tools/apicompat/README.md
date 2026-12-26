# NetBox API compatibility tools

Tools for working out how a NetBox release affects this provider before
writing any code. They produced the analysis behind [the roadmap](../../docs/ROADMAP.md).

| File | What it does |
|---|---|
| `fetch_schema.sh` | Starts a throwaway NetBox of any release with the repository's `docker-compose.yml`, saves its OpenAPI schema, and removes the stack again |
| `apicompat.py` | Compares two schemas and reports the changes to API operations the provider calls, grouped by the provider file that calls them |
| `record_responses.py` | Creates representative objects on a throwaway NetBox, records the API's responses into `internal/compat_unit_tests/testdata/<series>/`, and deletes the objects again |
| `test_apicompat.py` | Unit tests (`python3 -m pytest tools/apicompat`) |

The [NetBox API impact workflow](../../.github/workflows/api-impact.yml) runs both
every week against the newest NetBox release, and opens an issue with the report
the first time a release appears.

## Usage

```sh
tools/apicompat/fetch_schema.sh v4.1.11 schemas/4.1.11.json
tools/apicompat/fetch_schema.sh v4.7.7 schemas/4.7.7.json
python3 tools/apicompat/apicompat.py schemas/4.1.11.json schemas/4.7.7.json --output impact.md
```

`apicompat.py` needs only the Python standard library. It finds the operations
the provider calls by scanning `internal/` (tests excluded) for calls such as
`client.DcimAPI.DcimDevicesCreate(`.

## Reading the report

| Severity | Meaning | Examples |
|---|---|---|
| breaking | The provider can fail or misbehave against the new release | an operation or field it uses was removed; a request field became required or changed type; a choice value disappeared; a response field can now be null |
| codegen | Wire-compatible, but regenerating go-netbox changes Go types | IDs changing from int32 to int64 (4.7) |
| additive | New optional fields and choice values | new fields to expose as attributes |

Shape-only schema changes that send and receive the same JSON are normalised
away and never reported: references written as `oneOf(integer, Brief*Request)`
(4.2), bulk create bodies written as `oneOf(X, array<X>)` (4.4), and strings
written as `oneOf(pattern, empty string)` (4.6).

The report ends with the endpoints the new release adds that the provider
doesn't call yet: candidates for new resources.

## Limits

The report covers only what the schema expresses. Behaviour changes that leave
the schema alone need the acceptance matrix. Two found during the 4.2–4.7
analysis:

- 4.5 rejects tunnel terminations without `termination_id`, though the schema
  still marks the field nullable.
- 4.7 returns select custom field values as `{value, label}` objects, which the
  schema describes only as free-form custom field data.

## Recorded responses

`internal/compat_unit_tests` decodes real responses from every recorded NetBox
release into the go-netbox types the provider uses. It runs with the unit
tests, so no NetBox server is needed. To add a release (or re-record one),
start it and run:

```sh
python3 tools/apicompat/record_responses.py --url http://localhost:8047 --out internal/compat_unit_tests/testdata
```

`--only service_device,contact` writes just the fixtures whose names start with one of those, and keeps the others.

## Running the acceptance tests against another release

```sh
NETBOX_VERSION=v4.7.7 NETBOX_PORT=8047 docker compose -p nb47 up -d --wait
NETBOX_SERVER_URL=http://localhost:8047 NETBOX_API_TOKEN=0123456789abcdef0123456789abcdef01234567 make test-acceptance
docker compose -p nb47 down -v
```

Use a separate project name (`-p`) for each release: each project keeps its own
database volume, and a database can't move to an older NetBox.
