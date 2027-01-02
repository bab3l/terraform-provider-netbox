# Roadmap: NetBox 4.2–4.7 support

This plan takes the provider from NetBox 4.1 to the current NetBox release in as
few release lines as possible. It rests on an analysis of the APIs of NetBox
4.1.11, 4.2.9, 4.3.7, 4.4.10, 4.5.10, 4.6.10 and 4.7.7, and on running the full
acceptance suite against each of them. The tools behind that analysis are in
[`tools/apicompat`](../tools/apicompat/README.md).

## Release lines

| Provider | NetBox | go-netbox | Support |
|---|---|---|---|
| 0.1.x | 4.1 | v0.1.x | Ends on **2027-03-26**, 3 months after 0.2.0. Until then: security updates, dependency updates and serious bug fixes only, on the `release/0.1` branch. |
| 0.2.x | 4.2 – 4.7, plus newer 4.x releases once tested | v0.7.x, generated from the 4.7 API with tolerant decoding | Current line |
| 0.3.x | The next compatibility group (likely NetBox 5) | to come | Future; removes the aliases deprecated in 0.2 |

Rules:

- **A new minor version starts a compatibility group.** Patch releases carry fixes, new resources and newly tested NetBox versions, and never break the schema.
- **Each line gets a `release/0.N` branch** when the next line starts on `main`.
- **Users should pin three parts,** for example `version = "~> 0.2.0"`, so Terraform never moves them to the next line on its own.

### Why one line covers 4.2–4.7

- **All 503 API operations the provider uses exist in every release from 4.1 to 4.7.**
- **Most schema differences are shape-only.** Different ways of writing the same JSON don't need version-specific code once go-netbox normalises them:
  - references written as `oneOf(integer, Brief*Request)` (4.2)
  - bulk create bodies (4.4)
  - pattern-or-empty strings (4.6)
  - 64-bit IDs (4.7)
- **A client generated from the 4.7 schema with tolerant decoding works on 4.2–4.7.**
- **Version-specific behaviour is confined to three resources:**
  - `netbox_service` (parent object from 4.3)
  - `netbox_contact` (groups from 4.3)
  - `netbox_front_port` and its template (port mappings from 4.5)

  A capability check covers these.
- **Nothing ties 4.1 to the rest.** Its last release is old, and serving it from the same line would need the version branches everywhere that 4.2 changed.

## NetBox changes that affect the provider

| NetBox | Change | Provider impact |
|---|---|---|
| 4.2 | `prefix`/`cluster` `site` → `scope_type`/`scope_id` | New attributes; `site` kept as a deprecated alias |
| 4.2 | `circuit_termination` `site`/`provider_network` → `termination_type`/`termination_id` | New attributes; aliases |
| 4.2 | `circuit_group_assignment` `circuit` (provider attribute `circuit_id`) → `member_type`/`member_id` | New attributes; alias |
| 4.2 | Interface `mac_address` → MAC address objects | `netbox_mac_address` resource and `primary_mac_address`; `mac_address` read-only |
| 4.2 | Choice fields return null instead of `""` (e.g. cable `type`, FHRP `auth_type`) | Tolerant decoding; map both to null |
| 4.2 | `object_types` returned in a different order | Order-insensitive comparison (works on every version) |
| 4.3 | `service` `device`/`virtual_machine` → `parent_object_type`/`parent_object_id` | Capability check; aliases |
| 4.3 | `contact` `group` → `groups` | Capability check; alias |
| 4.4 | Custom field `validation_minimum`/`maximum` become decimals | Number attribute with a state upgrade |
| 4.5 | Front port (+ template) `rear_port`/`rear_port_position` → `rear_ports` mappings | Capability check; aliases |
| 4.5 | Tunnel termination `termination_id` and event rule `action_object_id` required | Never send null |
| 4.5 | User `is_staff` removed | Data source attribute becomes null on 4.5+ |
| 4.5 | v2 API tokens (`nbt_` prefix, Bearer); v1 deprecated in 4.6, removed in 5.0 | Recognise v2 tokens |
| 4.7 | Select/multiselect custom field values returned as `{value, label}` | Unwrap on read |
| 4.7 | Module bay `installed_module` no longer writable | Data source only |
| 4.7 | Service `port_mappings` (old fields deprecated) | Additive, in a 0.2.x patch |

## Schema changes in 0.2.0

0.2.0 is a new compatibility group, so it may change the schema; these are all
its changes:

- **Removed NetBox attributes stay as deprecated aliases,** with a deprecation warning, until 0.3:

  | Resource | Old attribute | New attribute | Alias works while |
  |---|---|---|---|
  | `netbox_prefix`, `netbox_cluster` | `site` | `scope_type` + `scope_id` | the scope is a site |
  | `netbox_circuit_termination` | `site`, `provider_network` | `termination_type` + `termination_id` | the target is a site or provider network |
  | `netbox_circuit_group_assignment` | `circuit_id` | `member_type` + `member_id` | the member is a circuit |
  | `netbox_service` | `device`, `virtual_machine` | `parent_object_type` + `parent_object_id` | the parent is a device or VM |
  | `netbox_contact` | `group` | `groups` | there's exactly one group |
  | `netbox_front_port` and its template | `rear_port`, `rear_port_position` | `rear_ports`, `positions` | there's exactly one mapping |

  Outside those cases the provider gives an error telling the user to switch to the new attribute.
- **Interface and VM interface `mac_address` becomes read-only.** Users move to the new `netbox_mac_address` resource plus `primary_mac_address`.
- **Custom field `validation_minimum`/`validation_maximum` become decimals.** Existing state upgrades automatically; NetBox 4.2–4.3 return a clear error for fractional values.
- **Component templates are replaced when `device_type` or `module_type` changes,** instead of failing at apply.
- **Device `location` is computed from the rack,** which removes the "inconsistent result" error.
- **Features an older NetBox lacks** fail with "requires NetBox 4.x or later".

## Phases

### Phase 0: Groundwork

1. This roadmap.
2. The analysis tools in `tools/apicompat`, plus a weekly workflow that reports the impact of each new NetBox release.
3. A test setup that takes any NetBox version (`NETBOX_VERSION`). It creates the v1 test token on 4.5+ and raises Granian's backpressure, which stalls parallel tests on the 4.5/4.6 images.
4. Test fixes that hold on every version:
   - random VRF route distinguishers
   - tunnel terminations attached to a real object
   - new tests for select and multi-select custom field values
5. go-netbox 0.1.7 with tolerant decoding, and provider 0.1.1 using it, tested with responses recorded from each NetBox version.
6. The `release/0.1` branch, with CI against 4.1 and Dependabot updates.

### Phase 1: go-netbox v0.7.0, generated from the NetBox 4.7 API

go-netbox is generated code. Every change goes into a generator input (`utils/fix-spec.py` or the template overrides in `utils/templates/`), never into generated files. Its tests are the kinds that survive regeneration:

- pytest for the generator scripts
- the post-generation check
- CI regenerating from the pinned schema and failing on any difference

The work:

1. **Spec-fix normalisations,** each commented, with the reason in ERRATA:
   - reference fields become 64-bit IDs
   - bulk create bodies become the single-object form
   - pattern-or-empty fields become plain strings
   - enums become open strings, with the allowed values exported as data
2. **Remove the four hand-written patch files,** re-expressed as spec fixes or template changes.
3. **Docs:** compatibility statement (4.2–4.7), CHANGELOG, `NetBoxVersion` constants.

**Status (2026-12-22): implemented in go-netbox PR #29,** tagged as v0.7.0 after merge. Two changes from the plan above:

- **Enums stay typed,** as one shared type per choice field (`PrefixStatusValue`, used by the response and every request variant). They are not open strings. Tolerant decoding already accepts values a type does not list, and typed enums keep the allowed values available as Go constants and `Allowed*Values` lists, which item 2 of Phase 2 can read. Hoisting also fixed a naming problem the plan had missed: the generator named shared enums after whichever schema came first, and 4.7's bulk schemas would have made a wireless link's status a `BulkCableRequestStatus`.
- **The patch files became one template feature, not spec fixes.** Only one of their behaviours mattered: a custom field's `default` is always sent, so null clears it. The patches themselves were NetBox 4.0 output and lacked three 4.1 fields.

Measured on the result:
- Generating from 4.2.9, 4.6.10 and 4.7.7 gives the same type name for every field the versions share (`utils/compare-field-types.py`).
- The provider's recorded responses from 4.1 to 4.7 all decode.
- Fields NetBox removed (for example a front port's `rear_port` before 4.5) can be read from, and sent through, `AdditionalProperties`. This is how the deprecated aliases reach 4.2–4.4.

### Phase 2: Provider 0.2.0

1. **Migration:** switch to go-netbox v0.7 using scripted rewrites:
   - `int32` → `int64`
   - reference objects → IDs, which removes the ID-pinning workaround
   - enum type renames (`PatchedWritablePrefixRequestStatus` → `PrefixStatusValue`, one type per choice field)
2. **Generated enum lists and docs:** validators and docs take allowed values from the schema, replacing about 50 hand-maintained lists.
3. **Version checks in one place:** a capability layer built from the NetBox version the provider reads at startup. Each capability's comment names the NetBox release and change it depends on.
4. **Fix the 13 affected resources one at a time.** Each fix includes:
   - the new attributes and the deprecated alias
   - translation for older servers
   - acceptance tests on both sides of the version boundary, for both alias and new forms
   - unit tests built from recorded responses
   - docs with "Requires NetBox ≥ X" and deprecation notes
   - code comments citing the NetBox change
5. **Fixes that work on every version:**
   - unwrap `{value, label}` custom field values
   - order-insensitive `object_types`
   - never send null `action_object_id`
6. **v2 tokens.**
7. **The schema changes listed above.**
8. **Allow interface terminations:** `netbox_tunnel_termination` should accept `dcim.interface` and `virtualization.vminterface`, which NetBox's own UI uses. Its validator only allowed devices and virtual machines.

**Status (2026-12-26): implemented,** released as 0.2.0. Besides the plan above:

- **`netbox_wireless_lan` has `scope_type` and `scope_id`,** which NetBox added in 4.2.
- **Updates keep fields that the provider has no attribute for,** such as a device's virtual chassis. They used to be cleared.
- **Custom fields:** values can have the types `decimal`, `datetime`, `object` and `multiobject`, and `default` is sent as a value of the field's type.
- **CI runs `terraform validate` on every example** and on the code in the guides (`tools/examples`), and compares the schema with the last release (`tools/schemaguard`).

### Phase 3: Release 0.2.0

- The full acceptance matrix passes on 4.2–4.7.
- An upgrade guide from 0.1 to 0.2 covers:
  - the order of the move: NetBox first, then the provider
  - the alias table, the MAC address change and the three-part version pin
- A support matrix and the 0.1 end-of-support date go in the README, the docs index and the Registry description.
- The 0.2.0 CHANGELOG entry opens with an upgrade note.

### Phase 4: 0.2.x patch releases

**Status (2026-12-27):** 0.2.1 has bug fixes only. 0.2.2 adds the resources below and `port_mappings`; see the CHANGELOG.

- **Resources for object types NetBox added in 4.2–4.7** (done):
  - virtual circuits, VLAN translation, owners, cable bundles, rack groups, VM types
  - cooling objects, module bay types, config context profiles, module type profiles
- **Service `port_mappings`** (done).
- **Next free IP address, prefix and VLAN** (done).
- **0.2.3** (done):
  - `owner` on the resources whose objects can have one (NetBox 4.5)
  - `vid_ranges` on `netbox_vlan_group`, and prefix lengths on `netbox_ip_range`
  - `cooling_method` on module types, and the cooling attributes of racks and rack types (NetBox 4.7)
  - `outer_height` on racks and rack types (NetBox 4.3)
- **0.2.4** (done): complete imports, and plan errors for values that NetBox requires
- **0.2.5** (done): experimental support for the plugin Custom Objects, and security fixes
- **Newer 4.x releases** once the impact report and the matrix pass.

### Phase 5: Ongoing

- Review the weekly impact report for each NetBox release.
- End 0.1.x support on schedule.
- Plan 0.3.x for NetBox 5, which removes:
  - v1 tokens
  - the rack dimension fields
  - service `protocol`/`ports`
  - custom scripts

0.3 also drops the 0.2 aliases.

## Testing

| When | NetBox versions | Suite |
|---|---|---|
| Every pull request (required checks) | 4.2, 4.4, 4.7 (one per behaviour region) | standard acceptance tests |
| Nightly (a failure opens an issue) | 4.2 – 4.7 | standard acceptance tests |
| Every pull request and nightly | 4.5, 4.6, 4.7 | acceptance tests for plugins |
| Weekly | 4.2, 4.7 | custom-field acceptance tests |
| `release/0.1` | 4.1 | standard tests on PRs, custom-field tests weekly |
| Docs-only pull requests | – | acceptance tests skipped |

- **Unit tests:** at least 50% coverage of mapping code and 100% of version-dependent branches, using recorded responses so no NetBox is needed.
- **Schema guard:** CI compares the provider schema with the last release of the same line; only additions pass.
- **Weekly impact report:** shows the changes in each new NetBox release before any code is written.

## Documentation

- **README and docs index:** support matrix, three-part pin, 0.1 end date.
- **Upgrade guide** from 0.1 to 0.2.
- **Troubleshooting:**
  - the Granian slowdown on the NetBox 4.5/4.6 Docker images
  - v1 token deprecation
  - stricter validation in 4.5
- **Generated attribute notes:** "Requires NetBox ≥ X" and deprecation notes.
- **CONTRIBUTING:** a runbook for adding a NetBox version (impact report → regenerate go-netbox → matrix → release).
