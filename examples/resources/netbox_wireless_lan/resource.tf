resource "netbox_site" "test" {
  name = "Test Site"
  slug = "test-site"
}

resource "netbox_wireless_lan" "test" {
  ssid        = "Test SSID"
  description = "Test wireless LAN for guest access"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "vlan_id"
      type  = "text"
      value = "100"
    },
    {
      name  = "bandwidth_limit"
      type  = "text"
      value = "10Mbps"
    },
    {
      name  = "auth_type"
      type  = "text"
      value = "WPA2-Enterprise"
    },
    {
      name  = "guest_network"
      type  = "boolean"
      value = "true"
    }
  ]

  tags = [
    "wireless-lan",
    "guest-network"
  ]
}

# Scope the wireless LAN to a site (NetBox 4.2 or later)
resource "netbox_wireless_lan" "scoped" {
  ssid       = "Office"
  scope_type = "dcim.site"
  scope_id   = netbox_site.test.id
}

# Optional: seed owned custom fields during import
import {
  to = netbox_wireless_lan.test

  identity = {
    id = "123"
    custom_fields = [
      "vlan_id:text",
      "bandwidth_limit:text",
      "auth_type:text",
      "guest_network:boolean",
    ]
  }
}
