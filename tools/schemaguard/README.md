# Provider schema guard

CI compares the provider's schema with the last release of the same line, and
fails unless every difference is an addition or a relaxation. Within a line,
a configuration that worked with one release has to work with the next.

| File | What it does |
|---|---|
| `check.sh` | The whole check: finds and downloads the last release, builds the working tree, compares the two |
| `dump_schema.sh` | Saves a provider binary's schema as JSON (`terraform providers schema -json`) |
| `schemaguard.py` | The comparison (Python 3.11+, standard library only) |
| `allowlist.toml` | The provider line, and the intended breaking changes |
| `test_schemaguard.py` | Unit tests (`python3 -m pytest tools/schemaguard`) |

Run it locally with `tools/schemaguard/check.sh`.

## What fails

| Kind | Change |
|---|---|
| `removed` | a resource, data source, attribute, block or function was removed or renamed |
| `type-changed` | an attribute has another type, or a block another nesting |
| `required` | an existing attribute became required, or a new one is |
| `read-only` | an attribute that could be configured no longer can |
| `not-computed` | an attribute is no longer computed |
| `sensitive`, `write-only` | an attribute became sensitive or write-only |
| `item-limit` | a block accepts fewer items, or needs more |
| `version-lowered` | the schema version went down, so existing state can't be read |

New resources and optional or computed attributes, deprecations, descriptions,
and required attributes becoming optional all pass.

## Allowing a breaking change

Only for changes `docs/ROADMAP.md` lists for the release. Add an entry to
`allowlist.toml` with the path and kind the guard printed, the baseline release,
and the reason, which reviewers check against the roadmap. An entry only applies
to its baseline, so the allowlist empties itself with each release; delete the
entries the guard then reports.

## Limits

The guard sees what Terraform's schema output contains. It doesn't see
validators, defaults, plan modifiers (such as replacement), or the difference
between integer and decimal numbers: both are `number`. Those need tests.
