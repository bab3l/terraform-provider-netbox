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
