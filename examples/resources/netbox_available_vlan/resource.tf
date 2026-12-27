resource "netbox_vlan_group" "campus" {
  name = "Campus"
  slug = "campus"
}

# A VLAN with the next free VLAN ID of the group
resource "netbox_available_vlan" "office" {
  group       = netbox_vlan_group.campus.id
  name        = "office"
  status      = "active"
  description = "Office network"
}

output "office_vlan_id" {
  value = netbox_available_vlan.office.vid
}
