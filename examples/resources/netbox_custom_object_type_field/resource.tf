resource "netbox_custom_object_type" "dhcp_scope" {
  name = "dhcp_scope"
  slug = "dhcp-scopes"
}

resource "netbox_custom_object_type_field" "name" {
  custom_object_type = netbox_custom_object_type.dhcp_scope.id
  name               = "name"
  type               = "text"
  primary            = true
  required           = true
}

resource "netbox_custom_object_type_field" "lease_time" {
  custom_object_type = netbox_custom_object_type.dhcp_scope.id
  name               = "lease_time"
  type               = "integer"
  default            = 86400
  validation_minimum = 300
}

resource "netbox_custom_object_type_field" "dns_servers" {
  custom_object_type = netbox_custom_object_type.dhcp_scope.id
  name               = "dns_servers"
  type               = "array"
  array_element_type = "text"
}

# An IP range. Deleting the range deletes the scope.
resource "netbox_custom_object_type_field" "range" {
  custom_object_type  = netbox_custom_object_type.dhcp_scope.id
  name                = "range"
  type                = "object"
  related_object_type = "ipam.iprange"
  on_delete_behavior  = "cascade"
}

# Another scope.
resource "netbox_custom_object_type_field" "failover" {
  custom_object_type  = netbox_custom_object_type.dhcp_scope.id
  name                = "failover"
  type                = "object"
  related_object_type = netbox_custom_object_type.dhcp_scope.object_type
}

# Devices and virtual machines.
resource "netbox_custom_object_type_field" "servers" {
  custom_object_type   = netbox_custom_object_type.dhcp_scope.id
  name                 = "servers"
  type                 = "multiobject"
  related_object_types = ["dcim.device", "virtualization.virtualmachine"]
}
