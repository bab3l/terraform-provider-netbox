---
page_title: "MAC addresses in provider 0.2"
subcategory: ""
description: |-
  How to move from mac_address on interfaces to MAC address objects.
---

# MAC addresses in provider 0.2

NetBox 4.2 turned MAC addresses into objects of their own. An interface can have several, and one of them can be its *primary* MAC address. Provider 0.2 follows that:

| Provider 0.1 | Provider 0.2 |
|--------------|--------------|
| `mac_address` on `netbox_interface` and `netbox_vm_interface` | A `netbox_mac_address` assigned to the interface, and a `netbox_interface_primary_mac_address` or `netbox_vm_interface_primary_mac_address` that makes it primary |

On the interface resources and data sources, `mac_address` (the address) and `primary_mac_address` (the ID of the `netbox_mac_address`) show the primary MAC address. Both are read-only on the resources. This applies to every NetBox release from 4.2 on, including 4.7, whose API accepts `mac_address` on interfaces again.

## Why there is a separate resource for the primary MAC address

NetBox needs a MAC address to be assigned to an interface before it can be the interface's primary one. The MAC address refers to the interface, so if the interface referred back to the MAC address, Terraform would report a dependency cycle. `netbox_device_primary_ip` solves the same problem for IP addresses.

## Migrating a configuration

Upgrade NetBox to 4.2 or later first. Its upgrade creates a MAC address object for every interface that had a `mac_address`, and makes it the primary one. Then upgrade the provider. Terraform now reports an error for each interface that sets `mac_address`:

```terraform
# Provider 0.1
resource "netbox_interface" "eth0" {
  device      = netbox_device.example.id
  name        = "eth0"
  type        = "1000base-t"
  mac_address = "00:1B:44:11:3A:B7"
}
```

1. Remove `mac_address` from the interface, and add the MAC address and the assignment. For a `netbox_vm_interface`, use `virtualization.vminterface` and `netbox_vm_interface_primary_mac_address`.
2. Add `import` blocks for the objects NetBox already created. The state has their IDs once Terraform has refreshed the interface.

```terraform
# Provider 0.2
resource "netbox_interface" "eth0" {
  device = netbox_device.example.id
  name   = "eth0"
  type   = "1000base-t"
}

resource "netbox_mac_address" "eth0" {
  mac_address          = "00:1B:44:11:3A:B7"
  assigned_object_type = "dcim.interface"
  assigned_object_id   = netbox_interface.eth0.id
}

resource "netbox_interface_primary_mac_address" "eth0" {
  interface           = netbox_interface.eth0.id
  primary_mac_address = netbox_mac_address.eth0.id
}

import {
  to = netbox_mac_address.eth0
  id = netbox_interface.eth0.primary_mac_address
}

import {
  to = netbox_interface_primary_mac_address.eth0
  id = netbox_interface.eth0.id
}
```

3. Run `terraform plan`. It should show the imports and no other changes. Apply it, then delete the `import` blocks.

References in `import` blocks need Terraform 1.6 or later. With an older version, or if other changes to the interface make its values unknown during the plan, look up the ID and use it instead: in NetBox under **Devices > MAC Addresses**, or with `terraform state show netbox_interface.eth0` after a `terraform apply -refresh-only`. Then run:

```shell
terraform import netbox_mac_address.eth0 <ID of the MAC address>
terraform import netbox_interface_primary_mac_address.eth0 <ID of the interface>
```

If you skip the imports, the configuration still applies, but NetBox then has two MAC address objects with the same address on the interface: the one from its upgrade and the one from Terraform.

## Moving and deleting MAC addresses

- NetBox refuses to move or unassign a MAC address while it is primary. The provider therefore replaces a `netbox_mac_address` when its assigned object changes, which gives it a new ID.
- NetBox deletes an interface's MAC addresses together with the interface.
- Destroying a primary MAC address resource leaves the MAC address assigned to the interface.
