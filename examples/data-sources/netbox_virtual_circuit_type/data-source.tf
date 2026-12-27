# Look up a virtual circuit type by ID
data "netbox_virtual_circuit_type" "by_id" {
  id = "123"
}

# Look up a virtual circuit type by name
data "netbox_virtual_circuit_type" "by_name" {
  name = "EVPN"
}

# Look up a virtual circuit type by slug
data "netbox_virtual_circuit_type" "by_slug" {
  slug = "evpn"
}

output "virtual_circuit_type_id" {
  value = data.netbox_virtual_circuit_type.by_slug.id
}
