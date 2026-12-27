---
page_title: "Upgrading from 0.1 to 0.2"
subcategory: ""
description: |-
  How to move from provider 0.1 (NetBox 4.1) to provider 0.2 (NetBox 4.2 to 4.7).
---

# Upgrading from 0.1 to 0.2

Provider 0.2 supports NetBox 4.2 to 4.7. Provider 0.1 supports NetBox 4.1 only, so you upgrade NetBox and the provider together.

Most configurations written for 0.1 work unchanged. The exception is `mac_address` on interfaces, which [has to be rewritten](#mac-addresses-of-interfaces).

~> **Deleting a site now deletes more.** From NetBox 4.2 on, deleting a site also deletes the prefixes, clusters and wireless LANs that are scoped to it, and those scoped to a location inside it. NetBox 4.1 refused to delete a site while a prefix or cluster used it. Check any plan that destroys or replaces a `netbox_site`: the plan doesn't show the objects that NetBox deletes along with it.

## Steps

1. **Start from a clean plan.** With provider 0.1 and NetBox 4.1, run `terraform plan` and apply or resolve whatever it shows.
2. **Back up the state** and the NetBox database. Once 0.2 has saved a `netbox_custom_field`, provider 0.1 can't read that state any more. To save a copy, run `terraform state pull > before-0.2.tfstate`.
3. **Upgrade NetBox** to 4.2 or later. Don't run Terraform with provider 0.1 against the new NetBox: 0.1 doesn't know the fields that NetBox replaced.
4. **Change the version constraint** and run `terraform init -upgrade`. Use three parts, so Terraform doesn't move you to 0.3 on its own:

   ```terraform
   terraform {
     required_providers {
       netbox = {
         source  = "bab3l/netbox"
         version = "~> 0.2.0"
       }
     }
   }
   ```

5. **Rewrite `mac_address`** where interfaces set it, as described in the [MAC address guide](mac-addresses).
6. **Run `terraform plan` and read it before you apply.** The changes to expect are listed [below](#what-the-first-plan-can-show).
7. **Replace the deprecated attributes** when it suits you, before 0.3.

## MAC addresses of interfaces

`mac_address` on `netbox_interface` and `netbox_vm_interface` is read-only, because NetBox 4.2 made MAC addresses objects of their own. A configuration that still sets it gets an error with the replacement to write. The [MAC address guide](mac-addresses) has the details, including how to import the objects that NetBox's upgrade created.

## Deprecated attributes

NetBox replaced these attributes. The old ones still work in 0.2, with a deprecation warning, and will be removed in 0.3. Switching to the new attribute for the same object plans no change.

| Resource | Deprecated | Use instead | The old attribute works while |
|---|---|---|---|
| `netbox_prefix`, `netbox_cluster` | `site` | `scope_type` and `scope_id` | the scope is a site |
| `netbox_circuit_termination` | `site`, `provider_network` | `termination_type` and `termination_id` | the target is a site or provider network |
| `netbox_circuit_group_assignment` | `circuit_id` | `member_type` and `member_id` | the member is a circuit |
| `netbox_service` | `device`, `virtual_machine` | `parent_object_type` and `parent_object_id` | the parent is a device or virtual machine |
| `netbox_contact` | `group` | `groups` | the contact has one group |
| `netbox_front_port`, `netbox_front_port_template` | `rear_port`, `rear_port_position` | `rear_ports` | the port has one mapping |

The data sources have the same deprecated attributes, and a few more. Using one in an expression gives the warning too.

| Data source | Deprecated | Use instead |
|---|---|---|
| `netbox_prefix` | `site_id` | `scope_type` and `scope_id` |
| `netbox_circuit_termination` | `site_name` | the `netbox_site` data source with `termination_id` |
| `netbox_circuit_group_assignment` | `circuit_cid` | the `netbox_circuit` data source with `member_id` |
| `netbox_front_port` | `rear_port_id`, `rear_port_name` | `rear_ports` |
| `netbox_front_port_template` | `rear_port_id` | `rear_ports` |

The new ID attributes are numbers, and Terraform converts an `id` for you. For example:

```terraform
resource "netbox_prefix" "example" {
  prefix     = "10.0.0.0/24"
  scope_type = "dcim.site"
  scope_id   = netbox_site.example.id
}
```

A front port's `rear_ports` is a list of mappings, and each one needs all three values:

```terraform
resource "netbox_front_port" "example" {
  device = netbox_device.example.id
  name   = "front1"
  type   = "8p8c"

  # Before: rear_port = netbox_rear_port.example.id and rear_port_position = 2
  rear_ports = [
    {
      position           = 1
      rear_port          = netbox_rear_port.example.id
      rear_port_position = 2
    }
  ]
}
```

If you also change a rear port from its name to its ID here, or the other way round, the plan shows an in-place update that changes nothing in NetBox.

If someone changes such an object in NetBox so that the old attribute can't describe it, the plan shows the difference, and applying it goes back to what the configuration says. For example, a contact configured with `group` loses groups that were added in NetBox. List them all in `groups` to keep them.

## What the first plan can show

- **Custom fields with a `json` default** get one in-place update. Provider 0.1 stored the default as text instead of JSON, and the update repairs that.
- **Custom fields with a text `default` in extra quotes.** The documentation of 0.1 said to write `default = "\"value\""`. NetBox stored those quotes as part of the text. Provider 0.2 still sends what you write, so remove the extra quotes if you don't want them; the plan then shows the change.
- **References that were read wrongly.** Provider 0.1.0 and 0.1.1 took a slug or name that starts with digits, such as `9200-switch`, for the ID 9200. If that left an object pointing to the wrong one, the plan shows the correction.
- **Resources marked as tainted.** If creating a resource failed with "Provider produced inconsistent result after apply", Terraform plans to replace it. To update it in place where possible, run `terraform untaint` on it first.
- **Virtual machines with virtual disks.** NetBox sets the `disk` of such a virtual machine to the total size of its virtual disks. Provider 0.2.0 planned to remove that value on every run, and applying the plan cleared it in NetBox. From 0.2.1 on, a `disk` that you don't configure is left alone. If 0.2.0 stored the total in the state, the plan shows `disk` going to null one last time. Applying that doesn't change it in NetBox. NetBox calculates a total that was cleared again when one of the virtual disks changes.
- **Front ports without a mapping,** if you used provider 0.1 with NetBox 4.5 or later. It created them without their rear port and without an error. The plan shows the missing mapping, and applying it adds the mapping in place. Devices built from a template that had no mapping have unmapped front ports as well. Terraform only sees the ones it manages, so check the others in NetBox.

## Changed behaviour

**Plans**

- **Component templates** are replaced when their `device_type` or `module_type` changes to another object. This used to fail at apply. A template that names its parent by a slug or model that changes in the same apply is replaced too; use the parent's `id` to avoid that.
- **Device `location`** follows the rack if you don't configure it. It shows as "known after apply" when something about a racked device changes.
- **Event rules** are replaced when you remove `action_object_id` on NetBox 4.2 to 4.4. NetBox 4.5 and later require it, and the plan reports an error if it's missing.
- **`netbox_custom_field`:** removing `validation_minimum` or `validation_maximum` clears it in NetBox. They can be fractions on NetBox 4.4 and later.

**Values set outside Terraform**

- Updating a device, module bay, platform, device role, config context, cable, virtual machine, wireless LAN or journal entry no longer clears fields that the resource has no attribute for, such as a device's virtual chassis. The provider can't restore what earlier updates cleared. NetBox's change log shows the old values.
- `netbox_wireless_lan` has `scope_type` and `scope_id`. A scope that you don't configure is left alone. Importing a wireless LAN reads its scope, so the plan shows its removal if the configuration doesn't have it.

**Stricter checks**

- A circuit termination needs a target and a service needs a parent. These are now validation errors; NetBox used to reject them at apply.
- An ID with other characters after the number, such as the route target `65000:1` in `netbox_l2vpn`, is an error. It used to be cut off or left out.
- `ike_policy` and `ipsec_policy` of `netbox_ipsec_profile` take an ID. The documentation asked for a name, which never worked.

**Data sources**

- `netbox_device_type` returns null instead of `""` for `subdevice_role`, `airflow` and `weight_unit` when they aren't set.
- `is_staff` of `netbox_user` is null on NetBox 4.5 and later, which removed the field.
- Custom field values: fractions are no longer rounded and have the type `decimal`; lists of anything but text have the type `json`; and selections have the type `select` or `multiselect` on NetBox 4.7.

## API tokens

Provider 0.2 accepts v2 API tokens (`nbt_...`), which NetBox has from 4.5 on. v1 tokens keep working on every supported release. NetBox has deprecated them, and plans to remove them in NetBox 5.

## Going back

Restore the NetBox database and the state from step 2, and set the version constraint back to `~> 0.1.0`.

Provider 0.1 gets security updates, dependency updates and fixes for serious bugs until 2027-03-26. See the [roadmap](https://github.com/bab3l/terraform-provider-netbox/blob/main/docs/ROADMAP.md).
