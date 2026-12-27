resource "netbox_virtual_circuit_type" "example" {
  name        = "EVPN"
  slug        = "evpn"
  color       = "2196f3"
  description = "Ethernet VPN services"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "service_owner"
      type  = "text"
      value = "network-team"
    }
  ]

  tags = [
    "wan"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_virtual_circuit_type.example

  identity = {
    id = "123"
    custom_fields = [
      "service_owner:text",
    ]
  }
}
