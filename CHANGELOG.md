# Changelog

## v0.2.5 (2027-01-02)

Security fixes, and experimental support for the NetBox plugin Custom Objects. No attributes were removed or renamed, and existing state keeps working.

### Security
- The provider no longer follows a redirect from https to http, which would send the API token unencrypted. It also doesn't send the data of a request to another host that a redirect names.
- If the provider can't read an object that NetBox returned, the error no longer includes the object, which can contain secrets such as that of a webhook.
- Debug logs no longer contain the values of custom fields.
- Terraform shows a warning if `server_url` starts with `http://`, except for the same computer, or if `insecure` is set. Until now, only the log mentioned `insecure`.
- The documentation of `netbox_webhook` explains how to keep a secret in `additional_headers` out of plans.

### Added
- **Custom Objects (experimental):** resources and data sources for the NetBox plugin [Custom Objects](https://github.com/netboxlabs/netbox-custom-objects) 1.0, on NetBox 4.5.2 and later. They may still change in a patch release. See the [guide](docs/guides/custom-objects.md).
  - `netbox_custom_object_type`, `netbox_custom_object_type_field` and `netbox_custom_object_type_constraint` define types. A type or field that still has data is only destroyed with `force_destroy`.
  - `netbox_custom_object` manages objects of any type.
  - Data sources read each of these. `netbox_custom_objects` finds objects by their fields, and `netbox_custom_object_links` finds those that refer to another object.

### Changed
- An update or a deletion is tried again if NetBox's database reports a deadlock. NetBox's own background work can cause one, for example while a field of a custom object type is deleted.

### Development
- Acceptance tests for plugins run on NetBox 4.5, 4.6 and 4.7 for every pull request.

## v0.2.4 (2026-12-30)

More complete imports, and errors in the plan for values that NetBox requires. No attributes were removed or renamed, and existing state keeps working.

### Fixed
- **Tags:** 66 resources left out the tags of an object that was imported by ID, so that the first plan added them. `netbox_journal_entry`, `netbox_tunnel_group` and `netbox_tunnel_termination` also did for an import by identity. If the configuration of an imported object has no `tags`, the first plan now shows that they are removed. That only affects the state: the tags stay in NetBox.
- **`netbox_config_context`:** an import includes `tags`, which decide which devices get the context.
- **`netbox_virtual_machine`:** an import includes `site`, unless NetBox takes it from the cluster.
- **`netbox_tunnel_termination`:** an import sets `outside_ip` to the ID of the address, as in a configuration, and not to the address.
- **`netbox_available_ip_address`, `netbox_available_prefix`:** the `id` of an import identity can include the parent, such as `prefix_id:12:345`. Only the import ID could.

### Changed
- The plan fails if a value is missing that NetBox requires. Until now, the apply did: `role_id` of `netbox_contact_assignment`, `comments` of `netbox_journal_entry`, `form_factor` of `netbox_rack_type`, and for new objects `version` of `netbox_ike_policy` and `role` of `netbox_tunnel_termination`. The documentation said that `version` defaults to 1, which is wrong.

### Development
- A unit test imports every resource, and fails if an attribute is missing.

## v0.2.3 (2026-12-27)

Owners on almost every resource, VLAN ID ranges, and more cooling attributes. No attributes were removed or renamed, and existing state keeps working.

The new attributes show no change if they aren't configured. A value that was set in NetBox is kept. Removing such an attribute later clears the value only if Terraform set it.

### Added
- **`owner`** (NetBox 4.5) on every resource whose object can have one, 99 in all, as the ID or name of a `netbox_owner`. The data sources of these objects have `owner` and `owner_id`, and the data sources that search for several objects, such as `netbox_devices`, have an `owner` filter.
- **`netbox_vlan_group`:** `vid_ranges`, the VLAN IDs that VLANs in the group can have, such as `["100-199", "300"]`. `netbox_available_vlan` picks from them.
- **`netbox_ip_range`:** `start_address` and `end_address` accept a prefix length, such as `10.0.0.10/24`. Addresses that `netbox_available_ip_address` allocates from the range then get it, instead of /32 or /128.
- **Cooling** (NetBox 4.7): `cooling_method` on `netbox_module_type`, and `cooling_capability` and `cooling_capacity` on `netbox_rack` and `netbox_rack_type` (resources and data sources).
- **`outer_height`** (NetBox 4.3) on `netbox_rack` and `netbox_rack_type` (resources and data sources).

### Changed
- **`netbox_rack`:** if an attribute differs from the rack type, the error says which one and shows both values. NetBox always copies these values from the rack type, and the apply failed with "Provider produced inconsistent result after apply".

### Fixed
- Importing an ID that doesn't exist now only gives "Cannot import non-existent remote object". Most resources reported "Missing Resource Identity After Read", which looks like a bug in the provider. The same happened when an object had been deleted in NetBox and the state came from a provider release without resource identities.
- **`netbox_ip_range`:** the first plan after an import by ID no longer removes `/32` or `/128` from the addresses.
- **`netbox_ip_range`:** if the configured addresses have no prefix length, the plan now shows when somebody changed the addresses or their prefix length in NetBox, and an apply restores them. Until now, only the next update of another attribute did, without showing it. To keep a prefix length that was set in NetBox, add it to the configuration.

### Development
- The standard acceptance tests run in two halves at the same time.

## v0.2.2 (2026-12-27)

New resources for objects that NetBox 4.2 to 4.7 added, and allocation of the next free address, prefix or VLAN. No attributes were removed or renamed, and existing state keeps working.

### ⚠️ Upgrading from 0.2.1

- `netbox_service` and `netbox_service_template` show a deprecation warning for `protocol` and `ports`. Both keep working until 0.3. Use `port_mappings` instead; switching plans no change.
- The new attributes on existing resources show no change if they aren't configured. A value that was set in NetBox is kept. Removing such an attribute later clears the value only if Terraform set it.
- If you use a resource or attribute that your NetBox is too old for, the plan fails and says which release it needs.

### Added

**Next free value** (all supported NetBox releases)
- **`netbox_available_ip_address`:** the next free IP address of a prefix or an IP range.
- **`netbox_available_prefix`:** the next free prefix of a given length in a prefix.
- **`netbox_available_vlan`:** a VLAN with the next free VLAN ID of a VLAN group.

NetBox picks the value once, when the resource is created. After that it stays the same.

**New resources and data sources**

| Resources and data sources | NetBox |
|---|---|
| `netbox_virtual_circuit_type`, `netbox_virtual_circuit`, `netbox_virtual_circuit_termination` | 4.2 |
| `netbox_vlan_translation_policy`, `netbox_vlan_translation_rule` | 4.2 |
| `netbox_module_type_profile` | 4.3 |
| `netbox_config_context_profile` | 4.4 |
| `netbox_owner`, `netbox_owner_group` | 4.5 |
| `netbox_rack_group`, `netbox_cable_bundle`, `netbox_virtual_machine_type` | 4.6 |
| `netbox_module_bay_type` | 4.7 |
| `netbox_cooling_source`, `netbox_cooling_feed`, `netbox_cooling_intake`, `netbox_cooling_outflow`, `netbox_cooling_intake_template`, `netbox_cooling_outflow_template` | 4.7 |

`comments` of `netbox_vlan_translation_policy` need NetBox 4.5. `tags` and `custom_fields` of `netbox_vlan_translation_policy` and `netbox_vlan_translation_rule` need NetBox 4.7.1, and `tags` of `netbox_config_context_profile` need NetBox 4.5.

**New attributes** (resources and data sources)

| Attribute | On | NetBox |
|---|---|---|
| `port_mappings` | `netbox_service`, `netbox_service_template` | 4.2; several protocols: 4.7 |
| `vlan_translation_policy` | `netbox_interface`, `netbox_vm_interface` | 4.2 |
| `profile`, `attributes` | `netbox_module_type` | 4.3 |
| `profile` | `netbox_config_context` | 4.4 |
| `group` | `netbox_rack` | 4.6 |
| `bundle` | `netbox_cable` | 4.6 |
| `virtual_machine_type` | `netbox_virtual_machine` | 4.6 |
| `module_bay_types` | `netbox_module_bay`, `netbox_module_bay_template`, `netbox_module_type` | 4.7 |
| `cooling_method` | `netbox_device`, `netbox_device_type` | 4.7 |

- A new `netbox_virtual_machine` with a type keeps the `platform`, `vcpus` and `memory` that NetBox takes from the type.
- **`netbox_interfaces` data source:** `vlan_translation_policy` in the results, and the filters `vlan_translation_policy` and `vlan_translation_policy_id`.

### Deprecated
- `protocol` and `ports` on `netbox_service` and `netbox_service_template` (resources and data sources). Use `port_mappings` instead. They will be removed in 0.3.

### Changed
- **`netbox_service` data source:** `protocol` and `ports` are null for a service with several protocols. `ports` was an empty list.

### Fixed
- **`netbox_service` and `netbox_service_template`:** `ports` that aren't in ascending order no longer fail with "Provider produced inconsistent result after apply" on NetBox 4.7.

## v0.2.1 (2026-12-27)

Bug fixes for 0.2.0. No attributes were removed or renamed, and existing state keeps working. Some values that NetBox rejects or misreads are now errors; see Changed.

### ⚠️ Upgrading from 0.2.0

Run `terraform plan` after the upgrade and read it before you apply. It can show changes that 0.2.0 missed or handled differently:

- **`airflow` of `netbox_device`** is now read from NetBox. If a configured airflow was changed outside Terraform, the first plan sets it back. This includes `airflow = ""` on a device that got its device type's airflow. Devices without the attribute get no change.
- **`disk` of `netbox_virtual_machine`,** if the virtual machine has virtual disks and the attribute isn't configured: the plan can show it going to null one last time. NetBox keeps its total.
- **`local_context_data` of `netbox_device` and `netbox_virtual_machine`:** removing the attribute now clears the data in NetBox. For an object that 0.2.1 hasn't updated yet, or that was imported, the provider can't tell whether Terraform set the data: it keeps the data and shows a warning. To clear it, apply `local_context_data = jsonencode({})` once and then remove the attribute.
- **`form_factor`, `desc_units` and `weight_unit` of `netbox_rack`, and `protocol` of `netbox_service_template`:** if you remove one of these before 0.2.1 has updated the object, NetBox keeps the value. To reset it, set the attribute to the value you want.
- **Disk sizes are in MB.** The documentation of `disk` (`netbox_virtual_machine`) and `size` (`netbox_virtual_disk`) said GB, but NetBox has always read these numbers as MB on the supported releases. The provider sends the same numbers as before. If you entered GB, correct your configuration.

### Fixed

**Values that updates cleared without showing it**
- **`netbox_device`:** updating a device whose `airflow` isn't configured no longer clears it. NetBox gives new devices the airflow of their device type.
- **`netbox_virtual_machine`:** an update no longer clears the `disk` total that NetBox calculates from the virtual disks, and there is no permanent diff.
- **`netbox_virtual_disk`:** virtual disks of the same virtual machine are changed one after the other. NetBox could miss one in its total.
- **`netbox_rack`:** an update no longer resets `form_factor`, `weight_unit`, `outer_unit` and `desc_units` that were set in NetBox and aren't configured.
- **`netbox_service_template`:** an update no longer sets a `protocol` that was set in NetBox and isn't configured to `tcp`.
- **`netbox_webhook` and `netbox_wireless_lan`:** an update no longer clears a `secret` or `auth_psk` that was set outside Terraform.
- **`netbox_virtual_machine`:** an update no longer clears a site that was set outside Terraform.

**Attributes that couldn't be removed**
- **Secrets:** removing `preshared_key` of `netbox_ike_policy` or `auth_key` of `netbox_fhrp_group` removes the secret from NetBox. Before, the apply succeeded and the secret stayed.
- Removing these clears them instead of failing: `description` and `comments` of `netbox_l2vpn`, `netbox_route_target` and `netbox_vlan`; `description`, `scope_type` and `scope_id` of `netbox_vlan_group`; `parent`, `bridge`, `lag` and `wwn` of `netbox_interface`; `master` of `netbox_virtual_chassis`; `serial` of `netbox_virtual_machine`; `length_unit` of `netbox_cable`; `weight_unit` of `netbox_rack_type`; and `base_choices` of `netbox_custom_field_choice_set` (NetBox 4.7).
- Removing `local_context_data`, or `form_factor` or `desc_units` of `netbox_rack`, had no effect on its own. Values that were set outside Terraform are kept.

**Values that were rejected or misread**
- **Values added with NetBox's `FIELD_CHOICES` setting** are accepted for the `status` of `netbox_circuit`, `netbox_device`, `netbox_location`, `netbox_rack`, `netbox_site`, `netbox_tunnel` and `netbox_virtual_device_context`, the `airflow` of `netbox_device`, `netbox_device_type` and `netbox_rack`, `priority` of `netbox_circuit_group_assignment`, and `kind` of `netbox_journal_entry`.
- **`netbox_rack`:** a `weight` that isn't a number, such as `"12.5kg"`, is an error. It was sent in part. Whole numbers that are too large for NetBox are an error instead of being left out.
- **`netbox_rack`, `netbox_virtual_disk`, `netbox_asn_range`:** a number written differently from how NetBox returns it, such as `"100.50"`, no longer fails with "Provider produced inconsistent result after apply".
- **`netbox_front_port`, `netbox_front_port_template`:** mapping to a rear port position that doesn't exist, or to the same one twice, is an error, in the plan where possible. NetBox 4.5 and later accept the first and fail with a server error on the second. An existing mapping of the first kind only gives a warning until you change it.
- **`netbox_interface_template`:** an import reads `enabled`.
- **`netbox_device`:** a device without a `platform` can be created if its device type has a default platform. It gets and keeps that platform. Before, the apply failed with "Provider produced inconsistent result after apply".

### Changed
- An invalid value for the attributes that accept `FIELD_CHOICES` values is reported by NetBox during apply. Before, the plan reported it.
- Negative weights, sizes, speeds and similar quantities, and `local_context_data` that isn't a JSON object, are validation errors. NetBox rejected them during apply, some with a server error.

### Documentation
- `netbox_device`, `netbox_module` and the component templates explain when `depends_on` is needed: a device that is created at the same time as its device type's templates can miss some of them.
- Attributes that keep their value when you remove them say so, for example `status` of `netbox_circuit`.

### Development
- go-netbox v0.7.1.
- Releases contain a manifest, so that the Terraform Registry shows plugin protocol 6.0 instead of 5.0.
- The acceptance tests use a v2 API token on NetBox 4.5 and later.
- A unit test checks every optional attribute of every resource: that it is read from NetBox, and that removing it has the documented effect.

## v0.2.0 (2026-12-26)

Supports NetBox 4.2 to 4.7. For NetBox 4.1, stay on 0.1.x, which gets security updates, dependency updates and serious bug fixes until 2027-03-26.

### ⚠️ Upgrading from 0.1.x

**Follow the [upgrade guide](docs/guides/upgrade-0.2.md).** In short: back up the state, upgrade NetBox to 4.2 or later first, then the provider, and pin `version = "~> 0.2.0"`. Read the first plan before you apply it.

- **Breaking:** `mac_address` on `netbox_interface` and `netbox_vm_interface` is read-only. Use `netbox_mac_address` with `netbox_interface_primary_mac_address` or `netbox_vm_interface_primary_mac_address`; see the [MAC address guide](docs/guides/mac-addresses.md).
- **NetBox deletes more along with a site.** From NetBox 4.2 on, deleting a site also deletes the prefixes, clusters and wireless LANs scoped to it or to a location inside it. NetBox 4.1 refused to delete a site that a prefix or cluster used. The plan doesn't show these deletions.
- Attributes that NetBox replaced still work, with a deprecation warning, until 0.3. They are listed under Deprecated.
- Provider 0.1 can't read a `netbox_custom_field` from a state that 0.2 has saved.

### Added
- **Scopes:** `scope_type` and `scope_id` on `netbox_prefix`, `netbox_cluster` and `netbox_wireless_lan` (resources and data sources), and as results and filters of `netbox_prefixes`.
- **MAC addresses:** the `netbox_mac_address` resource and data source, the two resources that make a MAC address primary, and `primary_mac_address` on interfaces and VM interfaces. The objects in `netbox_interfaces` have `mac_address` and `primary_mac_address`.
- **`netbox_circuit_termination`:** `termination_type` and `termination_id`, which also accept a region, site group or location.
- **`netbox_circuit_group_assignment`:** `member_type` and `member_id`, which also accept a virtual circuit.
- **`netbox_service`:** `parent_object_type` and `parent_object_id`, which also accept an FHRP group on NetBox 4.3 and later.
- **`netbox_contact`:** `groups`. More than one group requires NetBox 4.3.
- **`netbox_front_port` and `netbox_front_port_template`:** `rear_ports` and `positions`. Anything but one mapping of position 1 requires NetBox 4.5.
- **v2 API tokens** (`nbt_...`, NetBox 4.5 and later).
- **`custom_fields` and import type hints** accept the types `decimal` and `datetime`.
- **`netbox_tunnel_termination`** accepts `dcim.interface` and `virtualization.vminterface` as `termination_type`.
- **More values are accepted,** because the allowed values now come from NetBox's API schema: coaxial `netbox_cable` types (`rg-*`, `lmr-*`), `rear-to-side`, `bottom-to-top` and `top-to-bottom` airflow for `netbox_device` and `netbox_device_type`, `q-in-q` for `mode` of `netbox_interface`, `spb` for `netbox_l2vpn` and `spoke` for `role` of `netbox_tunnel_termination`. NetBox rejects a value that its release doesn't have.
- Object IDs above 2147483647. A reference with such a number is still looked up as a slug or name where those are accepted, as in 0.1.x.

### Deprecated
To be removed in 0.3:

| Resource or data source | Deprecated | Use |
|---|---|---|
| `netbox_prefix`, `netbox_cluster` | `site` (and `site_id` on the prefix data source) | `scope_type`, `scope_id` |
| `netbox_circuit_termination` | `site`, `provider_network` (and `site_name` on the data source) | `termination_type`, `termination_id` |
| `netbox_circuit_group_assignment` | `circuit_id` (and `circuit_cid` on the data source) | `member_type`, `member_id` |
| `netbox_service` | `device`, `virtual_machine` | `parent_object_type`, `parent_object_id` |
| `netbox_contact` | `group` | `groups` |
| `netbox_front_port`, `netbox_front_port_template` | `rear_port`, `rear_port_position` (and `rear_port_id`, `rear_port_name` on the data sources) | `rear_ports` |

### Changed
- **`netbox_custom_field`:** `validation_minimum` and `validation_maximum` accept decimals on NetBox 4.4 and later. Existing state is upgraded automatically.
- **`netbox_event_rule`:** removing `action_object_id` replaces the event rule on NetBox before 4.5. NetBox 4.5 and later require it, and a missing one is reported at plan time.
- **Custom field values in data sources:** decimals are no longer rounded and have the type `decimal`. Lists that contain anything but text have the type `json`. On NetBox 4.7, selections have the type `select` or `multiselect`.
- **`netbox_custom_field` data source:** `default` is valid JSON for `json`, `multiselect` and `multiobject` fields.
- **`netbox_device_type` data source:** `subdevice_role`, `airflow` and `weight_unit` are null instead of `""` when they aren't set.
- **`netbox_user` data source:** `is_staff` is null on NetBox 4.5 and later, which removed the field.
- **`netbox_circuit_termination`:** errors show NetBox's own message.
- Partial updates (`PATCH`) are retried after a `502`, `503` or `504` response or a connection error, as other updates already were.
- **`netbox_front_port_template`:** a `rear_port` name is looked up within the template's device type or module type.
- A circuit termination without a target and a service without a parent are reported at validation.
- The warning about an unsupported NetBox version is shorter, and a version the provider can't interpret has its own warning.
- When a reference that is only digits matches no object, the error explains that such a value is read as an ID.

### Fixed
- **Updates no longer clear values that were set outside Terraform.** Updating a device removed it from its virtual chassis. In the same way, updates cleared fields of module bays, platforms, device roles, config contexts, cables, virtual machines, wireless LANs and journal entries that the resource has no attribute for. The provider can't restore what earlier updates cleared; NetBox's change log shows the old values.
- **A slug or name that starts with digits,** such as `9200-switch`, is no longer read as the ID 9200. Import IDs, data source `id` values, and ID-only attributes such as `import_targets` of `netbox_l2vpn` with other characters after the number are errors instead of being cut off.
- **Front ports and their templates** were created without their rear port mapping on NetBox 4.5 and later. The plan now shows a missing or different mapping, and applying it repairs it. Devices created from a template without a mapping have unmapped front ports as well; check those that Terraform doesn't manage.
- **Component templates** are replaced when their `device_type` or `module_type` changes, instead of failing at apply.
- **`netbox_device`:** `location` is computed from the rack when it isn't configured, instead of failing with "Provider produced inconsistent result after apply".
- **`local_context_data`** of `netbox_device` and `netbox_virtual_machine` accepts JSON in any formatting. `netbox_config_context` no longer plans an update when only the formatting of `data` changes.
- **`netbox_event_rule`:** `conditions` works. It was sent as text, which NetBox rejects.
- **Custom fields:**
  - Values of type `object` (an ID) and `multiobject` (a JSON list of IDs) can be managed.
  - Integer values of 1000000 or more no longer cause an error.
  - `default` works for every type, and a `json` default is stored as JSON. Existing `json` defaults show a one-time update. Write a text default without extra quotes; the documentation of 0.1 was wrong.
  - Removing `validation_minimum` or `validation_maximum` clears it in NetBox.
  - Selections and URLs without a scheme are read correctly from NetBox 4.7.
- **`netbox_tag` and `netbox_custom_link`:** the order of `object_types` no longer matters.
- **`netbox_vlan`:** updating a Q-in-Q customer VLAN no longer fails.
- **`netbox_ipsec_profile`:** an `ike_policy` or `ipsec_policy` that isn't an ID is an error. The documentation asked for a name, which never worked.
- **`netbox_device_bay_template` data source:** a `device_type` given by slug is no longer ignored.
- Many documentation examples that didn't pass `terraform validate`, and value lists that were wrong or incomplete.

### Development
- go-netbox v0.7.0, generated from the NetBox 4.7 API.
- Pull requests run the acceptance tests on NetBox 4.2, 4.4 and 4.7. All supported releases are tested every night, and the custom field tests run weekly.
- CI checks that the provider schema only gains things within a release line (`tools/schemaguard`).
- NetBox version checks are in one place (`internal/netboxversion`).

## v0.1.3 (2027-01-02)

Security fixes from v0.2.5. Supports NetBox 4.1, as before. No schema changes. Security fixes for 0.1.x end on 2027-03-26.

### Security
- The provider no longer follows a redirect from https to http, which would send the API token unencrypted. It also doesn't send the data of a request to another host that a redirect names.
- If the provider can't read an object that NetBox returned, the error no longer includes the object, which can contain secrets such as that of a webhook.
- Debug logs no longer contain the values of custom fields.
- The documentation of `netbox_webhook` explains how to keep a secret in `additional_headers` out of plans.

## v0.1.2 (2026-12-26)

Supports NetBox 4.1, as before. No schema changes.

### Security
- **go-netbox v0.1.8:** the API client's debug logging no longer includes the API token. The provider never turns that logging on, so 0.1.x users were not exposed; this keeps the dependency free of the flaw.

### Fixed
- **Updating a device no longer removes it from its virtual chassis.** Any change to a `netbox_device` cleared its virtual chassis, which the resource has no attribute for, without showing it in the plan. In the same way, an update cleared the config template of a `netbox_platform` and the module of a `netbox_module_bay`, and made the provider's API user the author of a `netbox_journal_entry`. These values are now left alone. Removing `vc_position` from a device's configuration still takes the device out of its virtual chassis, because a member must have a position.
  *What to do:* check in NetBox whether devices that Terraform updated are still in their virtual chassis. The provider can't restore what earlier updates cleared; NetBox's change log shows the old values.
- **A slug or name that starts with digits is no longer read as an ID.** The device type slug `9200-switch` was looked up as ID 9200, which caused an error or a reference to the wrong object. This affected references in resources and data sources that accept a name.
  *What to do:* run `terraform plan`. If an apply failed earlier with "Provider produced inconsistent result after apply" because of this, the object in NetBox refers to the wrong object, and the plan shows the correction, such as `device_type = "9200" -> "9200-switch"`. A resource that was being created at the time is tainted, so the plan replaces it; to update it in place where possible, run `terraform untaint` on it first. Data sources can now return a different (the right) object.
- **Integer custom field values of 1000000 or more** no longer fail with "Provider produced inconsistent result after apply". The provider read the value back as `1e+06`.
- **Import IDs and data source `id` values** with other characters after the number are rejected. They were cut off at the first non-digit.
- **`netbox_l2vpn` route targets, and `parent`, `bridge` and `lag` of `netbox_interface`:** a value that isn't an ID is an error. It used to be left out, or cut off: the route target `65000:1` became ID 65000.

### Changed
- Partial updates (`PATCH`) are retried after a `502`, `503` or `504` response or a connection error, as other updates already were.
- When a reference that is only digits matches no object, the error explains that such a value is always read as an ID. If an object's slug or name is only digits, reference it by its ID.

## v0.1.1 (2026-12-20)

Supports NetBox 4.1, as before. No schema changes: existing configurations and state work as they are.

### Changed
- **More robust reading of NetBox responses** (go-netbox v0.1.7). A response that omits a field the API schema marks as required, or contains a choice value or label the provider doesn't know, no longer fails the whole operation. This matters mostly when NetBox is newer than 4.1. For example, NetBox 4.4+ renamed interface type labels, and creating or reading a wireless interface there used to fail with `… is not a valid InterfaceTypeLabel`. 0.1.x still supports only NetBox 4.1; see the [roadmap](docs/ROADMAP.md) for newer releases.

### Development
- **Unit tests read API responses recorded from every NetBox release from 4.1 to 4.7** (`internal/compat_unit_tests`), so this tolerance is tested without a NetBox server. `tools/apicompat/record_responses.py` re-records them.
- **Roadmap** for supporting NetBox 4.2–4.7 in a 0.2.x line ([docs/ROADMAP.md](docs/ROADMAP.md)).
- **`tools/apicompat`:** reports how a NetBox release changes the API operations the provider calls, grouped by provider file. A weekly workflow opens an issue with the report when a new NetBox release appears.
- **`docker-compose.yml` runs any NetBox release** (`NETBOX_VERSION`, `NETBOX_PORT`). It also creates the development API token on NetBox 4.5+, and stops the 4.5/4.6 images stalling under parallel tests.
- **Acceptance test fixes:**
  - VRF tests use random route distinguishers, so parallel runs no longer collide.
  - Tunnel termination tests attach to a real device, as NetBox 4.5+ requires.
  - New tests cover select and multi-select custom field values.

## v0.1.0 (2026-12-20)

### ⚠️ Upgrading from 0.0.x

0.1.0 changes no resource or data source schemas. Existing configurations and state work as they are, and no state migration is needed. It fixes several long-standing bugs, so **run `terraform plan` after upgrading and read the plan before you apply.** Some plans will show changes that were previously hidden.

To upgrade, set the version constraint and run `terraform init -upgrade`, then `terraform plan`:

```hcl
terraform {
  required_providers {
    netbox = {
      source  = "bab3l/netbox"
      version = "~> 0.1.0"
    }
  }
}
```

**1. Changes to references that were made in NetBox now show up.**
Before, a reference written as a name or slug (for example `tenant = "acme"`) was never checked against NetBox. If someone moved the device to another tenant or removed the tenant in the NetBox UI, Terraform didn't notice. Now the plan shows the difference, and applying it sets the value from your configuration again.
*What to do:* if the plan shows a change you didn't expect, someone changed it in NetBox. Apply to restore your configuration, or update the configuration to match NetBox.

**2. Objects renamed in NetBox need the new name in your configuration.**
If an object your configuration refers to by name was renamed in NetBox, the plan now shows an update. The state then holds the object's ID, so the plan reads like `"acme" -> "17"`. Applying it fails with "not found", because the old name no longer exists. Before, the stale name was accepted silently.
*What to do:* change the configuration to the new name, or better, to the object's ID (`netbox_tenant.acme.id`).

**3. A name that matches more than one object is now an error.**
Example: rack `R1` exists in two sites, and a device says `rack = "R1"`. Before, the provider either failed with "Multiple objects match the provided attributes" or quietly used whichever object NetBox listed first. Now it fails with:
> Rack lookup is ambiguous: 2 objects of type Rack match 'R1'. Reference the Rack by ID instead (for example, the id attribute of its resource or data source).

*What to do:* refer to the object by ID, either from the resource (`netbox_rack.r1_site_b.id`) or from a data source. References by ID now always work, even when the name exists more than once.

**4. Removing an optional attribute clears it in NetBox.**
Before, removing an optional attribute from the configuration (for example a device's `serial`, `tenant` or `rack`) left the old value in NetBox, and the apply failed with "Provider produced inconsistent result after apply". Now the value is cleared.
*What to do:* if you removed attributes from your configuration but want NetBox to keep those values, put them back before applying. The plan shows which attributes will be cleared. One exception: NetBox doesn't allow `base_choices` on `netbox_custom_field_choice_set` to be cleared, so it stays set as before.

**Provider configuration**
- `insecure = true` now really skips TLS certificate checks. Before, it only logged a message and certificates were still checked. If you set it by mistake, remove it.
- New optional `request_timeout` (seconds per API request, default 60; `NETBOX_REQUEST_TIMEOUT`). Before, requests had no timeout. Raise it if large requests to a slow NetBox time out.
- New optional `max_retries` (default 3; `NETBOX_MAX_RETRIES`; set `0` to turn retries off). Rate-limited requests (`429`) are always retried. Gateway errors and dropped connections are retried only for reads, `PUT` updates and deletes. Creates and `PATCH` updates are never retried after those errors, so they can't be applied twice.
- The provider supports NetBox 4.1.11 and warns, without failing, when it connects to a NetBox outside the 4.1 series.

**Rolling back**
Rolling back to 0.0.23 is safe. The schema and state format are the same, and state written by 0.1.0 (which may hold IDs instead of names for references) is read correctly by 0.0.23. The bugs described above come back.

**Building from source** now requires Go 1.26.

### ✨ Enhancements
- Provider settings `request_timeout` (seconds per API request, default 60; `NETBOX_REQUEST_TIMEOUT`) and `max_retries` (default 3; `NETBOX_MAX_RETRIES`). Requests NetBox did not process are retried with exponential backoff, honouring `Retry-After`: `429` for every request, and `502`/`503`/`504` or connection errors for reads, `PUT` updates and deletes. Creates and `PATCH` updates are not retried.
- The provider warns when the NetBox server is outside the supported 4.1 series, and states the supported version (4.1.11) in its documentation. The version comes from go-netbox v0.1.6 (`netbox.NetBoxVersion`).
- The User-Agent now identifies the provider version and the supported NetBox version.

### 🐛 Fixes
- `insecure = true` (or `NETBOX_INSECURE`) now actually skips TLS certificate verification; before, it only logged a message. `NETBOX_INSECURE` also accepts `1`/`TRUE`.
- **References to objects with non-unique names.** References are now sent to NetBox with the object's ID. Before, only the name or slug was sent, so a rack, VLAN, device, interface or IP address whose name exists more than once (for example, the same rack name in two sites, or VLAN 100 at every site) failed with "Multiple objects match the provided attributes", even when the configuration used the ID.
- **Ambiguous names are reported.** A reference by name or slug that matches more than one object now fails with an error asking for the ID, instead of using whichever object NetBox listed first.
- **Drift on references set by name or slug.** If a reference was changed or removed in NetBox (for example, a device moved to another tenant), the next plan now shows it. Before, it was only detected for references configured by numeric ID. A reference whose object was renamed in NetBox now also shows a difference, so the configuration can be updated.
- **Removing an optional attribute clears it in NetBox.** Before, the old value stayed and the apply failed with "Provider produced inconsistent result after apply". Fixed for `netbox_device` (`name`, `tenant`, `platform`, `serial`, `asset_tag`, `location`, `rack`, `position`, `face`, `airflow`), `netbox_device_type` (`default_platform`, `subdevice_role`, `airflow`, `weight_unit`), `netbox_inventory_item` (`parent`, `role`, `manufacturer`), `netbox_power_feed` (`rack`, `tenant`), `netbox_power_panel` (`location`), `netbox_wireless_lan` (`description`, `group`, `vlan`, `tenant`, `auth_psk`), `netbox_wireless_lan_group` (`description`), `netbox_wireless_link` (`ssid`), `netbox_location` (`facility`), `netbox_contact_assignment` (`priority`), `netbox_event_rule` (`conditions`), and the PoE/RF fields and parent references of `netbox_interface_template` and the other component templates.

### 🧹 Maintenance
- go-netbox v0.1.5 → v0.1.6 (same NetBox 4.1.11 API).
- Dependencies updated together, including terraform-plugin-framework 1.19.0, terraform-plugin-go 0.31.0, terraform-plugin-testing 1.16.0, grpc 1.86.0, golang.org/x/net 0.65.0 and golang.org/x/crypto 0.62.0; Go 1.26.
- Documentation regenerated, which also adds the previously undocumented interface `mode`/`tagged_vlans`/`untagged_vlan` attributes.
- Removed reference plan modifiers that never ran (they looked up a client that was never configured). Behaviour is unchanged.

### 🧪 Testing
- New acceptance tests reproduce each fix against NetBox 4.1.11 (`reference_correctness_test.go`, `optional_field_clearing_test.go`).
- CI now runs every unit-test package; before, it ran only one test file.
- New Acceptance workflow runs the acceptance tests against NetBox 4.1.11 on every pull request and push to `main`. The serial custom-field suite runs weekly and on demand.
- Acceptance tests no longer need `TF_ACC_PROVIDER_NAMESPACE`; fixed flaky tests that could pick the same random IP address, and a racy custom-field test.


## v0.0.23 (2026-02-07)

### ✨ Enhancements
- Added `local_config` to device resources for local context data management.
- Added interface VLAN support.

### 🐛 Fixes
- Removed virtual machine `config_context` from state to avoid unstable rendered context drift.
- Standardized HTTP status handling with helper utilities across resources.

### 🧪 Testing
- Acceptance tests: datasources, resources, customfields (2026-01-27).
- Added explicit dependency ordering in customfields device role import test to prevent custom field creation races.

### 🧹 Maintenance
- Cleaned whitespace and unused code across the provider.
- Updated Go module dependencies.

## v0.0.22 (2026-01-27)

### 🐛 Fixes
- Removed virtual machine `config_context` attribute to avoid unstable rendered context drift.

### 📚 Docs
- Updated device and virtual machine documentation and examples after config context removal.

## v0.0.21 (2026-01-27)

### 🐛 Fixes
- Fixed virtual machine `config_context` drift when local context data changes.
- Normalized reference resolution using generic lookup helpers across resources.

### 🧪 Testing
- Updated acceptance tests for reference normalization consistency.

## v0.0.20 (2026-01-27)

### 🐛 Fixes
- Stabilized virtual machine context handling by preserving null local context values and exposing computed config context.
- Reduced acceptance test flakiness by avoiding shared test identifiers for VLANs, IPs, and FHRP group IDs.

### 🧪 Testing
- Updated acceptance tests to use randomized VLAN VIDs, FHRP group IDs, and IP addresses for parallel safety.

### 📚 Docs
- Regenerated virtual machine documentation and refreshed the VM example to include local context usage.

## v0.0.19 (2026-01-26)

### 🐛 Fixes
- Normalize reference attributes to store numeric IDs in state after read/import, preventing inconsistent results when configs use names or slugs.

### 🧪 Testing
- Updated acceptance and customfields tests to use ID-based references where normalization applies.
- Acceptance and unit test suites executed successfully.

### 📚 Docs
- Regenerated documentation and refreshed resource examples to align with ID-based references.

## v0.0.18 (2026-01-21)

### 🐛 Fixes
- Ensure imported reference attributes store numeric IDs when state is unknown, preventing spurious diffs after import.

### 🧪 Testing
- Added import reference ID validation across acceptance tests for all resources.

## v0.0.17 (2026-01-20)

### ✨ Enhancements
- Added import identity support for custom field hints across resource examples, enabling explicit import seeding of custom fields.

### 🐛 Fixes
- Stabilized import identity handling for custom fields to avoid unintended plan changes when custom fields are omitted.
- Adjusted device custom fields preservation import test to use ID-based import for non-owned fields.

### 🧪 Testing
- Refined custom fields acceptance tests to validate import identity behavior and preservation semantics.

### 📚 Docs
- Refreshed examples and generated docs to include custom field import identity blocks.

### 🐛 Fixes
- Hardened datasource lookup handling to ignore unknown values across multiple datasources.

### 🧪 Testing
- Standardized acceptance test patterns and slug-tag usage for tunnel, tunnel group, tunnel termination, journal entry, and tenant tests.
- Added missing datasource lookup acceptance coverage for id/slug/name where supported.
- Documented script datasource lookup tests as skipped due to NetBox API filesystem limitations.

### 📚 Docs
- Regenerated documentation and removed legacy checklist docs.

## v0.0.15 (2026-01-15)

### 🧪 Testing Excellence: Comprehensive Acceptance Test Suite

#### Complete Test Coverage
Added comprehensive acceptance test suite achieving near 100% coverage across all 99 NetBox resources.

**Test Categories Implemented (100% Coverage):**
1. **Validation Tests** (270 tests) - Verify required fields and invalid inputs are properly rejected
2. **Import Tests** (99/99 resources) - Verify resources can be imported into Terraform state
3. **Update Tests** (99/99 resources) - Verify resources can be updated in-place
4. **Full Tests** (99/99 resources) - Verify all optional fields work correctly
5. **External Deletion Tests** (101/99 resources, 102%) - Verify provider handles resources deleted outside Terraform
6. **Remove Optional Fields Tests** (99/99 resources) - Verify optional fields can be removed without forcing recreation
7. **ID Preservation Tests** (99/99 resources) - Verify resource IDs are preserved during updates
8. **Consistency/LiteralNames Tests** (99/99 resources) - Verify reference fields accept both IDs and names consistently

**Test Statistics:**
- Total Tests: ~1,100+ acceptance tests
- Execution Time: ~7 minutes (parallelized)
- Pass Rate: 100% (all tests passing)
- Resources Covered: 99/99 (100%)

#### Test Infrastructure Improvements
- Implemented reusable test helpers in `internal/testutil/`
- Added comprehensive cleanup handlers to prevent resource leaks
- Parallel test execution for faster CI/CD
- Consistent test patterns make it easy to add new resources

#### Bug Fixes
- Fixed `rear_port_resource_test.go`: Changed incorrect `netbox_role` to `netbox_device_role`
- Fixed IP address `missing_prefix_length` test to use correct error pattern
- Updated validation error patterns to align with NetBox API 4.1.11 responses:
  - `ErrPatternInvalidEnum`: Added "not a valid choice" to match NetBox's enum validation
  - `ErrPatternRange`: Added "less than or equal|greater than or equal" for range validation
  - `ErrPatternInvalidFormat`: Added "Internal Server Error|KeyError" for 500 errors
  - `ErrPatternInconsistent`: New pattern for provider inconsistency errors

#### Development Tooling
- Added missing `check_no_local_go_mod_replaces.py` pre-commit hook script
- Script validates that go.mod doesn't contain local replace directives

**Impact:**
- **Provider Reliability**: Comprehensive test coverage ensures all resources work as expected
- **Regression Prevention**: Tests catch breaking changes before they reach production
- **Documentation**: Tests serve as working examples of resource usage
- **CI/CD Ready**: Tests can run in automated pipelines
- **Maintainability**: Consistent test patterns across all resources

## v0.0.14 (2026-01-10)

### ✨ Major Feature: AWS-style plural/query data sources
- Added AWS-style plural/query data sources using `filter { name, values }` blocks:
  - `netbox_devices`
  - `netbox_virtual_machines`
  - `netbox_ip_addresses`
  - `netbox_prefixes`
  - `netbox_interfaces`
- Query semantics:
  - Multiple `filter` blocks are ANDed.
  - Multiple values within a filter are ORed.
  - At least one filter is required to avoid accidental full listings.
- Added client-side custom field filtering for plural/query data sources:
  - `custom_field` (existence)
  - `custom_field_value` (`field=value`)

### 🧪 Testing & tooling
- Added unit tests and acceptance tests (including customfields acceptance suites).
- Improved customfields acceptance execution reliability by ensuring package discovery includes the `customfields` build tag.
- Added convenience scripts for running unit tests and acceptance tests.
- Added a VS Code task for running customfields acceptance tests serially.

### 📚 Docs & examples
- Added/updated examples for the plural/query data sources.
- Updated generated docs for the new data sources.

## v0.0.13 (2026-01-08)

### 🎉 Major Feature: Custom Fields Partial Management

#### Critical Bug Fix - Data Loss Prevention
**BREAKING**: Custom fields now use merge semantics instead of replace-all semantics. This fixes a critical data loss bug where updating resources without `custom_fields` in the configuration would DELETE all custom fields in NetBox.

**Impact**: 🟢 **LOW IMPACT** - This is a bug fix that makes existing configurations work better. No configuration changes are required.

#### The Problem (v0.0.12 and earlier - BROKEN ❌)
```hcl
# Step 1: Create device with custom fields via NetBox UI
# Custom fields: environment="production", owner="team-a", cost_center="12345"

# Step 2: Manage device with Terraform (no custom_fields in config)
resource "netbox_device" "server" {
  name        = "server-01"
  device_type = netbox_device_type.example.id
  site        = netbox_site.example.id
  # custom_fields omitted - we only want to manage device properties
}

# Step 3: Update any property (e.g., description)
resource "netbox_device" "server" {
  name        = "server-01"
  device_type = netbox_device_type.example.id
  site        = netbox_site.example.id
  description = "Updated description"  # Changed this
  # custom_fields still omitted
}

# ❌ BUG: All custom fields in NetBox are DELETED!
# Lost data: environment, owner, cost_center - ALL GONE!
```

#### The Solution (v0.0.13 - FIXED ✅)
```hcl
# Same scenario - custom fields preserved automatically
resource "netbox_device" "server" {
  name        = "server-01"
  device_type = netbox_device_type.example.id
  site        = netbox_site.example.id
  description = "Updated description"
  # custom_fields omitted
}

# ✅ FIXED: All custom fields in NetBox are PRESERVED!
# Data intact: environment="production", owner="team-a", cost_center="12345"
```

#### New Partial Management Capabilities

**Pattern 1: Manage Only Specific Fields** (Recommended)
```hcl
resource "netbox_device" "server" {
  name = "server-01"
  # ... other required fields ...

  # Manage only these fields - others preserved
  custom_fields = [
    {
      name  = "environment"
      type  = "text"
      value = "production"
    },
    {
      name  = "managed_by_terraform"
      type  = "boolean"
      value = "true"
    }
  ]
}
# Result: environment and managed_by_terraform managed by Terraform
#         All other custom fields (owner, cost_center, etc.) preserved in NetBox
```

**Pattern 2: External Management** (No custom_fields block)
```hcl
resource "netbox_device" "server" {
  name = "server-02"
  # ... other required fields ...

  # custom_fields intentionally omitted
  # All custom fields managed externally (NetBox UI, automation, etc.)
}
# Result: Terraform manages device properties only
#         All custom fields preserved, never touched by Terraform
```

**Pattern 3: Explicit Removal** (Empty value)
```hcl
resource "netbox_device" "server" {
  name = "server-03"
  # ... other required fields ...

  custom_fields = [
    {
      name  = "old_field"
      type  = "text"
      value = ""  # Remove this specific field
    }
  ]
}
# Result: old_field removed from NetBox
#         Other custom fields preserved
```

**Pattern 4: Remove All Fields** (Empty list)
```hcl
resource "netbox_device" "server" {
  name = "server-04"
  # ... other required fields ...

  custom_fields = []  # Explicitly clear all
}
# Result: ALL custom fields removed from NetBox
```

#### Filter-to-Owned State Management

Terraform state now uses a "filter-to-owned" pattern for custom fields:

| Configuration | Terraform State | NetBox State | Behavior |
|--------------|----------------|--------------|----------|
| `custom_fields` omitted | `null` or `[]` | All fields preserved | No changes to NetBox |
| `custom_fields = []` | `[]` | All fields cleared | Explicit clear all |
| `custom_fields = [a, b]` | `[a, b]` only | `[a, b]` + unowned preserved | Merge: owned managed, unowned preserved |
| Remove `b` from config | `[a]` only | `[a]` + `b` preserved | Field `b` preserved in NetBox, invisible to Terraform |

**Key Insight**: Terraform state shows only what Terraform manages. Fields not in your config are preserved in NetBox but won't appear in state (no drift).

#### Resources Fixed (All 80 Resources - 100% Coverage)

**Batch 1**: Core utilities (62d3b92)
- Added `ApplyCustomFieldsWithMerge()` helper function
- Added `PopulateCustomFieldsFilteredToOwned()` helper function
- Foundation for merge-aware pattern

**Batch 2**: Device resource pilot implementation (d2629a5)
- `netbox_device` - First resource with complete implementation

**Batch 3**: Circuits & VPN resources (39e8316, e71db6d, 6a2dc77)
- `netbox_circuit`, `netbox_circuit_type`, `netbox_circuit_termination`
- `netbox_circuit_group`, `netbox_circuit_group_assignment`
- `netbox_provider`, `netbox_provider_account`, `netbox_provider_network`
- `netbox_l2vpn`, `netbox_l2vpn_termination`
- `netbox_tunnel`, `netbox_tunnel_group`, `netbox_tunnel_termination`

**Batch 4**: High-priority IPAM resources
- `netbox_ip_address`, `netbox_prefix`, `netbox_vlan`, `netbox_aggregate`
- `netbox_asn`, `netbox_ip_range`, `netbox_vlan_group`, `netbox_rir`
- `netbox_route_target`, `netbox_vrf`, `netbox_asn_range`
- `netbox_l2vpn_termination_group`

**Batch 5**: DCIM resources (788965d, df2bd8e, 3f102da, d444523, 08454c2)
- `netbox_site`, `netbox_rack`, `netbox_location`, `netbox_device_role`
- `netbox_device_type`, `netbox_region`, `netbox_manufacturer`
- `netbox_device_bay`, `netbox_cable`, `netbox_interface`
- `netbox_inventory_item`, `netbox_console_port`, `netbox_power_port`
- `netbox_rear_port`, `netbox_front_port`, `netbox_console_server_port`
- `netbox_power_outlet`, `netbox_power_panel`, `netbox_rack_role`
- `netbox_rack_reservation`, `netbox_virtual_chassis`, `netbox_site_group`
- `netbox_module_bay`, `netbox_power_feed`

**Batch 6**: Virtualization & Tenancy resources (22d2aae, c732932, 916188d, c677df6)
- `netbox_virtual_machine`, `netbox_cluster`, `netbox_cluster_type`
- `netbox_tenant`, `netbox_cluster_group`, `netbox_tenant_group`
- `netbox_contact_group`, `netbox_contact`, `netbox_contact_role`
- `netbox_contact_assignment`

**Batch 7**: Wireless, Extras & Services (f11e83a, 466245d, 1612dbb, 9be1135)
- `netbox_wireless_lan`, `netbox_wireless_lan_group`, `netbox_wireless_link`
- `netbox_config_context`, `netbox_service`, `netbox_service_template`

**Batch 8**: Documentation & Examples (b71320a, 2ca9375, 80044c8, a443321, caefb91, 6b057c2, 4260df7, 56fdb8a, d501950, dc8c708, 58660ae, f21b4ba, 2c6690a, 48b816e, 4551b6b, f81e7e8)
- Updated all 67 resource examples with custom fields patterns
- Regenerated all provider documentation

**Batch 9**: VPN/IPSec resources (1475e89)
- `netbox_ike_policy`, `netbox_ike_proposal`
- `netbox_ipsec_policy`, `netbox_ipsec_profile`, `netbox_ipsec_proposal`

**Batch 10**: DCIM Infrastructure resources (44c13d7, 7b1a48e, cdbb01e)
- `netbox_console_server_port`, `netbox_module`, `netbox_rack_type`

**Batch 11**: Virtualization & Assignment resources (ec0ff2c, 26b4157, c93673b, 7919ed9)
- `netbox_virtual_device_context`, `netbox_virtual_disk`, `netbox_vm_interface`

**Batch 12**: Extras & Roles resources (70a7d41, 5d59168)
- `netbox_event_rule`, `netbox_fhrp_group`, `netbox_inventory_item_role`
- `netbox_journal_entry`, `netbox_role`

**Batch 13**: VPN Tunnel resources - Code quality (5d59168)
- `netbox_tunnel` - Refactored from manual merge logic to helper functions
- Simplified code from ~80 lines to ~15 lines for custom fields handling

#### Testing Coverage

**Comprehensive Test Suite**: 80+ acceptance tests created
- Each resource has `CustomFieldsPreservation` test
- Many resources have additional tests:
  - `CustomFieldsFilterToOwned` (4-step comprehensive test)
  - `importWithCustomFieldsAndTags` (import verification)
  - `CustomFieldsExplicitRemoval` (removal scenarios)
- All tests passing ✅

**Test Pattern Examples**:
```go
// Preservation test (4 steps)
// 1. Create with custom_fields
// 2. Update without custom_fields (verify preserved)
// 3. Import to verify preservation
// 4. Re-add custom_fields (confirm values intact)

// Filter-to-owned test (5 steps)
// 1. Create with field_a
// 2. Add field_b outside Terraform
// 3. Update field_a (verify field_b untouched)
// 4. Remove field_a from config (verify both preserved)
// 5. Re-add field_a (confirm both values intact)
```

### 🐛 Bug Fix: Nullable Field Handling

#### Critical Bug Fix - Incorrect Field Removal
Fixed a bug where removing nullable field values (tenant, location, role, etc.) from Terraform configuration would fail with errors like "Field may not be set to null" instead of properly clearing the fields in NetBox.

**Impact**: 🟢 **LOW IMPACT** - This is a bug fix that makes field removal work correctly. Existing configurations continue to work unchanged.

#### The Problem (v0.0.12 and earlier - BROKEN ❌)
```hcl
# Step 1: Create resource with nullable field
resource "netbox_site" "example" {
  name   = "Site A"
  tenant = netbox_tenant.example.id
}

# Step 2: Remove the nullable field from config
resource "netbox_site" "example" {
  name = "Site A"
  # tenant removed
}

# ❌ BUG: Terraform fails with error
# Error: Field may not be set to null: 'tenant'
```

#### The Solution (v0.0.13 - FIXED ✅)
```hcl
# Same scenario - field removal works correctly
resource "netbox_site" "example" {
  name = "Site A"
  # tenant removed
}

# ✅ FIXED: Field properly cleared in NetBox
# Update succeeds, tenant field set to null in NetBox
```

#### Resources Fixed (22 Resources - 47 Fields Total)

Fixed nullable field handling in 22 resources across 47 different fields:

**Infrastructure Resources** (Batch 1):
- `netbox_asn` - tenant
- `netbox_asn_range` - tenant
- `netbox_circuit` - tenant
- `netbox_route_target` - tenant
- `netbox_vrf` - tenant
- `netbox_wireless_link` - tenant
- `netbox_ip_address` - vrf, tenant
- `netbox_ip_range` - vrf, tenant, role

**Core Infrastructure** (Batch 2):
- `netbox_site` - tenant, region, group
- `netbox_location` - parent, tenant
- `netbox_cluster` - group, tenant, site
- `netbox_tenant` - group

**Network Resources** (Batch 3):
- `netbox_prefix` - site, vrf, tenant, vlan, role
- `netbox_vlan` - site, group, tenant, role
- `netbox_vm_interface` - untagged_vlan, vrf

**Device Resources** (Batch 4):
- `netbox_rack` - location, tenant, role, rack_type
- `netbox_device_bay` - installed_device
- `netbox_platform` - manufacturer
- `netbox_virtual_machine` - tenant, platform, cluster, role

**Additional Resources** (Batch 5):
- `netbox_cable` - tenant
- `netbox_circuit_group` - tenant
- `netbox_l2vpn` - tenant

#### Technical Implementation

All nullable fields now use the correct `SetXxxNil()` API pattern when fields are removed from configuration:

```go
// Before (BROKEN)
if plan.Tenant.IsNull() {
    updateData.SetTenant(0)  // ❌ WRONG: API rejects 0 as invalid
}

// After (FIXED)
if plan.Tenant.IsNull() {
    updateData.SetTenantNil()  // ✅ CORRECT: API clears the field
}
```

#### Testing Coverage

**50 new acceptance tests** added to verify nullable field behavior:
- Tests verify fields can be set, updated, and removed correctly
- Tests confirm field removal doesn't cause API errors
- Comprehensive coverage across all 22 affected resources

**Test Results**: ✅ All 152 acceptance tests passing

### 🧪 Test Infrastructure Improvements

#### Fixed Test Race Conditions
Resolved race conditions in acceptance test suite where custom field tests interfered with parallel tests.

**Changes**:
- Moved `custom_field_resource_test.go` to separate serial test suite
- Isolated custom field tests with build tag `//go:build customfields`
- Renamed 3 tests to better reflect their purpose:
  - `TestAccContactAssignmentResource_full` → `TestAccContactAssignmentResource_withTags`
  - `TestAccContactRoleResource_full` → `TestAccContactRoleResource_withTags`
  - `TestAccCircuitTerminationResource_full` → `TestAccCircuitTerminationResource_withTags`
- Removed custom field creation from parallel suite tests

**Test Organization**:
- **Parallel suite** (`resources_acceptance_tests`): Tests all resources except custom fields (fast execution)
- **Serial suite** (`resources_acceptance_tests_customfields`): Tests custom field functionality (isolated, no race conditions)

**Benefits**:
- ✅ No more race condition failures
- ✅ Faster parallel test execution
- ✅ Maintained complete test coverage (tags, field updates, etc.)
- ✅ Improved test reliability and debugging

#### Migration Guide

**✅ No Configuration Changes Required**

Existing configurations will work better after this update:

**Before (v0.0.12)**:
- Risk of data loss when updating resources
- Had to include all custom fields to prevent deletion
- Could not mix Terraform and external management

**After (v0.0.13)**:
- No data loss - fields automatically preserved
- Can manage only specific fields, others preserved
- Mix Terraform and external management safely

**If You Were Using Workarounds**:

```hcl
# Workaround 1: lifecycle ignore_changes (can remove)
resource "netbox_device" "server" {
  # ...
  lifecycle {
    ignore_changes = [custom_fields]  # ← Can remove if you want partial management
  }
}

# Workaround 2: Including all fields (can simplify)
resource "netbox_device" "server" {
  # ...
  custom_fields = [
    { name = "field1", type = "text", value = "value1" },
    { name = "field2", type = "text", value = "value2" },
    # ... 20+ more fields ...  # ← Can remove fields you don't want to manage
  ]
}
```

#### Benefits of This Release

- ✅ **Fixes critical data loss bug** - No more deleted custom fields
- ✅ **Enables partial management** - Manage only what you need
- ✅ **Preserves external changes** - NetBox UI and automation coexist with Terraform
- ✅ **Zero config changes required** - Existing configs work better automatically
- ✅ **100% resource coverage** - All 80 resources fixed
- ✅ **Comprehensive testing** - 80+ tests ensure correctness
- ✅ **Better UX** - Cleaner plans, no unexpected deletions

### Technical Details

#### Implementation Approach
- **Merge-aware pattern**: Update operations merge config with existing state
- **Filter-to-owned state**: State shows only fields managed by Terraform
- **Helper functions**: Centralized logic in utility functions
- **Comprehensive tests**: Acceptance tests verify all scenarios

#### Files Modified
- **80 resource files** - All resources updated with merge-aware pattern
- **2 utility files** - New helper functions for merge logic
- **80+ test files** - Comprehensive preservation and filter-to-owned tests
- **67 example files** - Updated with custom fields usage patterns
- **104 documentation files** - Regenerated with latest examples

#### Performance Impact
- **Negligible**: < 1% overhead for state read during Update
- **No additional API calls**: Uses in-memory state, not API reads
- **Same behavior for Create/Read**: Only Update path affected

### Known Limitations

- **Import behavior**: Custom fields are not imported by default (use `ignore_changes` for import)
- **Type attribute required**: Custom fields must include `type` attribute in v0.0.13+

### Related Pull Requests

- Full implementation across all 13 batches
- 80+ test files added
- Documentation and examples updated

### Contributors

Special thanks to everyone who reported the data loss issue and provided feedback during development.

---

## v0.0.12 (2026-01-06)

### Code Quality Improvements

#### HTTP Status Code Standardization
*   **Replaced 185 HTTP status code literals with named constants**
    - Datasources: 20 files updated (200 → http.StatusOK, 404 → http.StatusNotFound)
    - Test utilities: 4 files updated (cleanup_dcim.go, cleanup_ipam_and_circuits.go, check_destroy_dcim.go, check_destroy_ipam_and_circuits.go)
    - Improved code readability and maintainability
    - Consistent error handling patterns across codebase

#### Provider Factory Consolidation
*   **Centralized provider initialization across 115 test files**
    - Replaced 400 inline ProtoV6ProviderFactories declarations with testutil.TestAccProtoV6ProviderFactories
    - Removed ~1,100 lines of duplicate boilerplate code
    - Single source of truth for provider configuration
    - Files updated:
      - resources_acceptance_tests: 56 files
      - datasources_acceptance_tests: 39 files
      - resources_acceptance_tests_customfields: 20 files

#### Bug Fixes
*   **Fixed acceptance test IP address conflicts**
    - Updated virtual_device_context and tunnel_termination tests
    - Replaced hardcoded IPs with testutil.RandomIPv4Address()
    - Tests now run reliably without collision errors

### Technical Details

#### Files Modified
*   **24 files** - HTTP status code constant updates (20 datasources + 4 testutil)
*   **115 test files** - Provider factory pattern consolidation
*   **2 test files** - Random IP address generation

#### Benefits
*   **Code Maintainability**: Centralized patterns easier to update
*   **Readability**: Named constants vs magic numbers
*   **Test Reliability**: Random IPs prevent test collisions
*   **Developer Experience**: Less boilerplate, clearer intent

## v0.0.11 (2025-12-30)

### Features & Improvements

See v0.0.10 release notes below for full details on the Terraform Integration Test Suite.

## v0.0.10 (2025-12-29)

### Features & Improvements

#### Terraform Integration Test Suite
*   **Complete Phase 10: All 204 Terraform Integration Tests Passing**
    - 206 test invocations across 204 unique test directories
    - 100% pass rate (206/206 successful)
    - ~3 hours of comprehensive end-to-end validation
    - Tests cover all 101 resource types and 103 data source types

**Test Coverage by Category:**
- DCIM: 80+ tests (devices, racks, interfaces, ports, components, templates)
- IPAM: 40+ tests (IP addresses, prefixes, VLANs, ASNs, aggregates)
- Virtualization: 20+ tests (VMs, clusters, disks, interfaces)
- Circuits: 20+ tests (circuits, providers, terminations)
- VPN & Security: 20+ tests (tunnels, IPSec, IKE policies)
- Wireless & Tenancy: 15+ tests
- Extras: 15+ tests (webhooks, events, templates, configs)

**Test Organization:**
- Batch 10.1-10.10: 204 tests organized by dependency and functionality
- Each batch achieves 100% pass rate
- Average test execution: 35-50 seconds (includes setup, apply, verify, cleanup)

#### Test Infrastructure Improvements
*   **Enhanced Resource Cleanup**
    - Added pre-cleanup for aggregates to prevent overlapping aggregate errors
    - Added pre-cleanup for IP ranges to prevent overlapping range errors
    - Intelligent multi-iteration cleanup handling dependencies
    - Comprehensive deletion order mapping for 70+ resource types
*   **Configuration Standardization**
    - All test configurations include proper terraform block
    - Consistent required_providers configuration across all tests
    - Proper dependency ordering for resource and data source tests

#### Bug Fixes in Test Configurations
*   **Fixed Port Template Issues (Batch 10.5)**
    - Corrected rear_port reference in front_port_template (ID → NAME)
    - Fixed missing terraform blocks in device component templates
    - Port template tests now fully passing
*   **Fixed Data Source Schema Issues (Batch 10.6)**
    - Corrected front_port data source outputs to match actual schema
    - Removed unsupported attribute references
    - Aligned test patterns with other successful data sources
*   **Fixed IP Data Overlaps (Batch 10.7)**
    - Added aggregate and IP range pre-cleanup to prevent conflicts
    - Resolves "400 Bad Request" from overlapping network ranges
    - Enables reliable test execution across multiple runs

### Breaking Changes

#### Removed Duplicate `_id` Computed Fields
*   **Removed duplicate ID fields from 24 resources**
    - These fields duplicated information already available in primary reference fields
    - Primary fields (tenant, cluster, site, etc.) work for all references
    - Removed fields were causing unnecessary plan noise with "(known after apply)"
    - State migration is automatic (Terraform drops removed computed fields)

**Resources affected and fields removed:**
- `netbox_device`: device_type_id, role_id, tenant_id, platform_id, site_id, location_id, rack_id (7 fields)
- `netbox_virtual_machine`: site_id, cluster_id, role_id, tenant_id, platform_id (5 fields)
- `netbox_rack`: site_id, location_id, tenant_id, role_id, rack_type_id (5 fields)
- `netbox_rack_type`: manufacturer_id (1 field)
- `netbox_vlan`: site_id, tenant_id (2 fields)
- `netbox_vrf`: tenant_id (1 field)
- `netbox_route_target`: tenant_id (1 field)
- `netbox_site_group`: parent_id (1 field)
- `netbox_tenant_group`: parent_id (1 field)
- `netbox_tenant`: group_id (1 field)
- `netbox_region`: parent_id (1 field)
- `netbox_location`: parent_id (1 field)
- `netbox_platform`: manufacturer_id (1 field)

**Migration Guide:**

If you were referencing `_id` fields in your configuration:

```hcl
# Before (v0.0.9)
resource "netbox_ip_address" "example" {
  tenant = netbox_virtual_machine.vm.tenant_id  # ❌ No longer available
}

# After (v0.0.10)
resource "netbox_ip_address" "example" {
  tenant = netbox_virtual_machine.vm.tenant     # ✅ Use primary field
  # OR reference the source directly:
  tenant = netbox_tenant.my_tenant.id
}
```

**Primary reference fields work with name, slug, or ID:**
```hcl
resource "netbox_virtual_machine" "vm" {
  tenant = "tenant-name"              # ✅ Works
  tenant = "tenant-slug"              # ✅ Works
  tenant = netbox_tenant.test.id     # ✅ Works
  tenant = netbox_tenant.test.name   # ✅ Works
}
```

**Benefits of this change:**
- Cleaner plans: No more `(known after apply)` noise for ID fields
- Simpler state: Less duplication
- Easier maintenance: Fewer fields to manage
- Better UX: One consistent way to reference resources

### Technical Details

#### Files Modified
*   **13 resource files** - Removed 24 duplicate computed ID fields from model structs, schemas, and state mapping
*   **1 test file** - Updated platform_resource_test.go to remove manufacturer_id from expected computed fields
*   **1 test script** - Enhanced run-terraform-tests.ps1 with aggregate and IP range pre-cleanup functions
*   **204 test configurations** - Updated with terraform blocks and proper provider configuration

#### Impact Analysis
*   **High**: Configurations explicitly referencing `._id` fields must be updated
*   **Medium**: Plans become cleaner without `(known after apply)` noise
*   **Low**: State migration is fully automatic

#### Validation
*   **All 204 Terraform integration tests passing** (100% pass rate)
*   **All resource and data source types validated**
*   **Cross-resource references verified**
*   **State management and drift detection confirmed**

## v0.0.9 (2025-12-29)

### Bug Fixes

#### Fixed display_name Field Issues
*   **Removed display_name field from all 100 resources**
    - The field was showing "(known after apply)" in plans unnecessarily
    - It returned the resource's own Display value, not referenced resource names
    - Added no user value while adding plan noise and complexity
    - Removed from: all DCIM, IPAM, Circuits, Virtualization, Tenancy, and Extras resources

#### Fixed Reference Attribute Plan Display
*   **Reference attributes now preserve user-specified format**
    - Previously: `tenant = "My Tenant" -> "42"` (unwanted ID conversion)
    - Now: `tenant = "My Tenant"` (preserves name/slug as specified)
    - Affects 47 resources with reference fields (tenant, cluster, site, vlan, etc.)
    - Fix: Updated `UpdateReferenceAttribute` in state_helpers.go to prefer name/slug over ID
*   **Comprehensive test coverage**
    - 7 reference preservation tests verify no drift occurs
    - All 150+ consistency tests passing
    - Manual testing confirms correct behavior in real Terraform workflows

#### Fixed Acceptance Test Failures
*   **Fixed 18 test failures in 3 groups:**
    - Group 1: display_name schema issues (CircuitGroup, ClusterGroup, ConfigContext) - 3 tests
    - Group 2: Reference persistence (CircuitGroup, ConfigContext) - 2 tests
    - Group 3: External deletion handling (ClusterGroup, Contact, ContactAssignment) - 3 tests
*   **Improved test reliability**
    - 7 tests updated with unique email addresses for parallel execution
    - MAC address handling normalized (case-insensitive)
    - JSON data properly normalized in ConfigContext
    - 404 errors properly handled in external deletion tests

### Technical Details

#### Files Modified
*   **100 resource files** - Removed display_name field (model, schema, state mapping)
*   **1 utility file** - Enhanced UpdateReferenceAttribute function
*   **1 test file** - Added IPAddress reference preservation test
*   **7 test files** - Fixed bugs and improved test reliability

#### Breaking Changes
*   **display_name field removed** - Users should not be referencing this computed field
    - Impact: Low (field was non-functional and confusing)
    - Migration: Remove any references to `.display_name` in configurations
    - The field never worked as intended and caused plan noise

### Statistics
*   **109 files modified**
*   **All unit tests passing** (resources, datasources, utils)
*   **All 150+ consistency tests passing**
*   **18 test failures fixed**
*   **7 tests improved for reliability**

## v0.0.8 (2025-12-29)

### Major Improvements

#### Resources
*   **Complete Test Coverage:** Added external deletion tests for all 99 resources (100% coverage)
    - Tests verify graceful handling when resources are deleted outside Terraform
    - Resources are cleanly removed from state without errors
    - Comprehensive coverage across all resource types
*   **Code Refactoring:** Extracted common patterns into reusable utility functions
    - ~2,000 lines of code removed through refactoring
    - Improved maintainability and consistency
    - Better error handling patterns

#### Datasources
*   **Enhanced Error Handling:** Added 404 error handling to 21 datasources (Phase 1)
    - cable, cable_termination, circuit_group_assignment, circuit_termination
    - config_template, contact_assignment, event_rule
    - fhrp_group_assignment, interface_template, inventory_item
    - inventory_item_role, inventory_item_template, journal_entry
    - l2vpn_termination, module_bay_template, notification_group
    - rack_reservation, virtual_device_context, wireless_lan
    - wireless_lan_group, wireless_link
    - Clear, actionable error messages when resources don't exist
*   **Improved Test Coverage:** Enhanced test coverage for 32 datasources (Phase 2)
    - Split combined tests into granular, focused test functions
    - 81 new tests added (79 passed, 2 skipped)
    - Easier debugging with specific test functions for each lookup method
    - Consistent naming conventions (byID, byName, bySlug, IDPreservation)

#### Utilities & Infrastructure
*   **New Utility Functions:** Added comprehensive helper libraries
    - `internal/utils/state_helpers.go` - State management utilities (296 lines)
    - `internal/utils/request_helpers.go` - API request helpers (178 lines)
    - `internal/schema/attributes.go` - Common schema attributes (90 lines)
    - `internal/utils/state_helpers_test.go` - Comprehensive tests (444 lines)
*   **Improved Code Quality:**
    - Reduced code duplication across resources
    - Consistent error handling patterns
    - Better type safety with utility functions
    - 100% test coverage for utilities

### Statistics
*   **252 files modified** with improved quality
*   **~2,000 lines removed** through refactoring
*   **1,008 lines added** in utilities and tests
*   **11,580 insertions, 13,600 deletions** (net reduction)
*   **Test pass rate:** 97.5% (79/81 datasource tests passed)

## v0.0.3 (2025-12-16)

### Bug Fixes

*   **Custom Fields:** Fixed a panic that occurred when custom fields contained non-string values (e.g., `float64` from JSON unmarshalling). The provider now safely handles different types and converts them to strings where appropriate.
*   **Data Sources:** Fixed an issue where `display_url` was incorrectly treated as a required field in some data sources, causing errors when reading resources where this field was missing or null.

## v0.0.2 (2025-12-15)

*   Initial release with support for Netbox v4.1.11.
