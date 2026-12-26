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

resource "netbox_prefix" "test" {
  prefix      = "10.0.0.0/24"
  scope_type  = "dcim.site"
  scope_id    = netbox_site.test.id
  vlan        = netbox_vlan.test.id
  status      = "active"
  description = "Primary datacenter subnet"
  comments    = "Main server network segment"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "subnet_purpose"
      type  = "text"
      value = "servers"
    },
    {
      name  = "vlan_id"
      type  = "integer"
      value = "100"
    },
    {
      name  = "dhcp_enabled"
      type  = "boolean"
      value = "false"
    },
    {
      name  = "gateway_ip"
      type  = "text"
      value = "10.0.0.1"
    }
  ]

  tags = [
    "production",
    "datacenter"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_prefix.test
  identity = {
    id = "123"
    custom_fields = [
      "subnet_purpose:text",
      "vlan_id:integer",
      "dhcp_enabled:boolean",
      "gateway_ip:text",
    ]
  }
}
