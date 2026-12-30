# Contributing to terraform-provider-netbox

Thank you for your interest in contributing!

## License and Contributor Terms
- This project is licensed under the Mozilla Public License 2.0 (MPL-2.0).
- By contributing, you agree that your contributions are licensed under MPL-2.0.
- Include the MPL-2.0 notice where appropriate for new files.

## Development Prerequisites
- Go 1.26 or later
- Terraform 1.0+
- Docker, to run NetBox for the acceptance tests (`docker compose up -d --wait` starts the newest supported release)

## Workflow
- Fork the repo and create a feature branch.
- Run `make dev` or:
  - `go fmt ./...`
  - `go vet ./...`
  - `go test ./internal/... -v`
- For acceptance tests, see Testing section below.
- Ensure docs are generated: `c:\GitRoot\terraform-plugin-docs\tfplugindocs.exe generate --provider-dir=. --rendered-website-dir=docs`.
- After changing an example or a guide, run `python3 tools/examples/validate.py` (needs Go and Terraform, but no NetBox). CI fails if one is invalid or uses a deprecated attribute.

## Testing

### Unit Tests (Fast)
```bash
make test-fast
```
Runs unit tests only (~1-2 minutes).

### Acceptance Tests (Requires NetBox)
Set environment variables:
```bash
export NETBOX_SERVER_URL="http://localhost:8000"
export NETBOX_API_TOKEN="0123456789abcdef0123456789abcdef01234567"
```

#### Option 1: Parallel Tests Only (Recommended for Development)
```bash
make test-acceptance
```
Runs ~150 parallel-safe tests in 30-40 minutes. **This is the fastest option for development cycles.**

#### Option 2: Custom Field Tests Only (Serial Execution)
```bash
make test-acceptance-customfields
```
Runs 41 custom field tests serially in 60-90 minutes. These tests are separated because custom fields are global per content type in NetBox and cause conflicts when run in parallel.

#### Option 3: Plugin Tests Only
```bash
docker compose -f docker-compose.yml -f docker-compose.plugins.yml -p plugins up -d --build --wait
make test-acceptance-plugins
```
Runs the tests for NetBox plugins in about 3 minutes. The other options skip them, unless NetBox has the plugin.

#### Option 4: Full Test Suite
```bash
make test-acceptance-all
```
Runs all acceptance tests except those for plugins (2-3 hours total). Use this before submitting PRs.

### NetBox Versions in CI

| When | NetBox | Suite |
|---|---|---|
| Pull requests and pushes to `main` | 4.2, 4.4, 4.7 | parallel tests |
| Pull requests, pushes to `main` and nightly | 4.5, 4.6, 4.7 | plugin tests |
| Nightly | 4.2 – 4.7 | parallel tests |
| Weekly | 4.2, 4.7 (and 4.1 for `release/0.1`) | custom field tests |

- **Pull requests that only change documentation** skip the acceptance tests.
- **The patch releases are listed in one place,** [`tools/acceptance/netbox-versions.json`](tools/acceptance/netbox-versions.json). When the newest one changes, change the default in `docker-compose.yml` too; a unit test compares them.
- **Another release or suite:** run the Acceptance workflow by hand on your branch, for example with `netbox` set to `4.5`.
- **A failed scheduled run** opens an issue, or comments on the open one.

### Support for a NetBox Plugin
Resources for plugins are in this provider, below `internal/plugins`. They only need the plugin if a configuration uses them. To add a plugin:

1. Create a package below `internal/plugins`, such as `internal/plugins/customobjects`. Describe the plugin with a `pluginapi.Plugin`. Its `Require` reports a missing or outdated plugin, and its `Request` calls the API below `/api/plugins/`, which go-netbox doesn't have.
2. Add its resources and data sources to `internal/plugins/plugins.go`.
3. Add the plugin to `test/netbox/plugins`, and its tests to `make test-acceptance-plugins`. If it doesn't support every NetBox release there, change `plugins` in `tools/acceptance/netbox-versions.json`.
4. Exempt the resources in `notSimulated` in `internal/compat_unit_tests`, because the simulated NetBox has no plugins, and add them to `TestPluginRemoved`.
5. Write a guide in `templates/guides`.

### Why Two Test Packages?
Custom field tests are in `internal/resources_acceptance_tests_customfields/` with build tag `customfields`. This separation:
- Speeds up normal test runs (saves 60-90 minutes)
- Prevents database deadlocks from parallel custom field creation/deletion
- Allows CI to run parallel tests concurrently and serial tests sequentially

### Legacy Command
```bash
make testacc
```
Still available - runs all tests with `TestAcc` prefix.

## Release Lines and Maintenance Branches

Each provider minor version supports one group of NetBox releases ([roadmap](docs/ROADMAP.md)). `main` holds the newest line; older lines live on `release/0.N` branches.

| Branch | Provider line | NetBox | Status |
|---|---|---|---|
| `main` | 0.2.x | 4.2 – 4.7 | in development |
| `release/0.1` | 0.1.x | 4.1 | security, dependency and serious bug fixes until 3 months after 0.2.0 |

- **Fix on `main` first,** then backport: open a PR against `release/0.N` with the fix cherry-picked (`git cherry-pick -x <commit>`), titled with a `(0.N)` scope, e.g. `fix(0.1): …`.
- **Fixes that only apply to an old line** go straight to its branch.
- **Release a maintenance version** by adding its CHANGELOG section on the branch and tagging there (`v0.1.2` on `release/0.1`). Bring the CHANGELOG section back to `main` too.
- **Both branches are protected the same way:** `build-test` and `lint` must pass, and the branch must be up to date before merging.
- **What runs where:** CI and the acceptance suite run for pull requests on both. Dependabot opens updates for both. The weekly custom-field suite tests both lines; it starts from `main`, because GitHub only runs schedules on the default branch.

## Commit and PR Guidelines
- Use clear, descriptive commit messages.
- Include tests for new functionality (unit + acceptance when applicable).
- Update examples and docs as needed.
- Link related issues in PR description.

## Code Style
- Use terraform-plugin-framework (not terraform-plugin-sdk).
- Prefer diagnostics for error handling.
- Use `tflog` for structured logging.
- Follow patterns defined in `RESOURCE-IMPLEMENTATION-TODO.md`.
- **Optional fields must handle null values** - see [Optional Field Null Handling](#optional-field-null-handling).

## Optional Field Null Handling
All optional fields must explicitly clear their values when set to null to prevent "inconsistent result" errors.

### Required Pattern
```go
if !data.FieldName.IsNull() && !data.FieldName.IsUnknown() {
    request.SetFieldName(data.FieldName.ValueString())
} else if data.FieldName.IsNull() {
    request.SetFieldName("")  // Clear the field
}
```

### Testing Requirement
Include a test that verifies optional fields can be removed:
- Use `testutil.TestRemoveOptionalFields()` helper
- Or add removal step to existing tests
- See [docs/TESTING_OPTIONAL_FIELDS.md](docs/TESTING_OPTIONAL_FIELDS.md)

### PR Checklist for Optional Fields
- [ ] All optional fields in `buildXRequest()` have `else if IsNull()` handling
- [ ] Test case verifies optional fields can be removed from config
- [ ] Test case verifies fields can be re-added after removal

## Security
- Do not include secrets or tokens in code or tests.
- Report vulnerabilities via the process in `SECURITY.md`.

## Questions
Open a GitHub discussion or issue for design questions before large changes.
