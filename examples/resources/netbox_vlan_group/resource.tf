resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_vlan_group" "test" {
  name        = "Test VLAN Group"
  slug        = "test-vlan-group"
  scope_type  = "dcim.site"
  scope_id    = netbox_site.test.id
  description = "Primary VLAN group for datacenter"

  # VLANs in this group can only have these VLAN IDs
  vid_ranges = ["100-199", "300"]

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "vlan_range"
      type  = "text"
      value = "100-199"
    },
    {
      name  = "group_purpose"
      type  = "text"
      value = "production"
    },
    {
      name  = "max_vlans"
      type  = "integer"
      value = "100"
    }
  ]

  tags = [
    "vlan-group",
    "datacenter"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_vlan_group.test

  identity = {
    id = "123"
    custom_fields = [
      "vlan_range:text",
      "group_purpose:text",
      "max_vlans:integer",
    ]
  }
}
