resource "netbox_prefix" "campus" {
  prefix = "10.30.0.0/16"
  status = "container"
}

# The next free /24 of a prefix
resource "netbox_available_prefix" "office" {
  parent_prefix_id = netbox_prefix.campus.id
  prefix_length    = 24
  status           = "active"
  description      = "Office network"
}

# An address in the new prefix
resource "netbox_available_ip_address" "gateway" {
  prefix_id   = netbox_available_prefix.office.id
  description = "Gateway"
}

output "office_prefix" {
  value = netbox_available_prefix.office.prefix
}
