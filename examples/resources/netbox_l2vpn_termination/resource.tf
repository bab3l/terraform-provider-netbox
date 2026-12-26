resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_vlan" "test" {
  vid    = 100
  name   = "Test VLAN"
  site   = netbox_site.test.id
  status = "active"
}

resource "netbox_l2vpn" "test" {
  name = "Test L2VPN"
  slug = "test-l2vpn"
  type = "vxlan"
}

resource "netbox_l2vpn_termination" "test" {
  l2vpn                = netbox_l2vpn.test.id
  assigned_object_type = "ipam.vlan"
  assigned_object_id   = netbox_vlan.test.id

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "termination_side"
      type  = "text"
      value = "A"
    },
    {
      name  = "bandwidth_mbps"
      type  = "integer"
      value = "1000"
    }
  ]

  tags = [
    "l2vpn-endpoint",
    "site-a"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_l2vpn_termination.test

  identity = {
    id = "123"
    custom_fields = [
      "termination_side:text",
      "bandwidth_mbps:integer",
    ]
  }
}
