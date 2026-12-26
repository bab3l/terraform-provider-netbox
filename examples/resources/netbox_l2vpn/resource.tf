resource "netbox_l2vpn" "test" {
  name        = "Test L2VPN"
  slug        = "test-l2vpn"
  type        = "vxlan"
  identifier  = "1000"
  description = "VXLAN overlay for datacenter interconnect"
  comments    = "Layer 2 VPN for stretched VLANs"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "vni"
      type  = "integer"
      value = "10000"
    },
    {
      name  = "mtu"
      type  = "integer"
      value = "9000"
    },
    {
      name  = "encryption_enabled"
      type  = "boolean"
      value = "true"
    }
  ]

  tags = [
    "vxlan",
    "datacenter-interconnect"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_l2vpn.test

  identity = {
    id = "123"
    custom_fields = [
      "vni:integer",
      "mtu:integer",
      "encryption_enabled:boolean",
    ]
  }
}
