resource "netbox_vlan_group" "campus" {
  name = "Campus"
  slug = "campus"

  # netbox_available_vlan only allocates these VLAN IDs
  vid_ranges = ["100-199", "300-399"]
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
