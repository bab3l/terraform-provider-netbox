# Look up a MAC address by ID
data "netbox_mac_address" "by_id" {
  id = "123"
}

# Look up a MAC address by address
data "netbox_mac_address" "by_address" {
  mac_address = "00:1B:44:11:3A:B7"
}

# NetBox allows the same address on several objects: pick the one on an interface
data "netbox_mac_address" "on_interface" {
  mac_address          = "00:1B:44:11:3A:B7"
  assigned_object_type = "dcim.interface"
  assigned_object_id   = 42
}

output "mac_address_interface_id" {
  value = data.netbox_mac_address.by_address.assigned_object_id
}
