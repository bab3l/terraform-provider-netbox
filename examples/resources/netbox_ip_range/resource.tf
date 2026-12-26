resource "netbox_ip_range" "test" {
  start_address = "10.0.0.1"
  end_address   = "10.0.0.10"
  status        = "active"
  description   = "DHCP pool for guest WiFi"
  comments      = "Reserved IP range for dynamic allocation"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "range_purpose"
      type  = "text"
      value = "dhcp-pool"
    },
    {
      name  = "allocation_type"
      type  = "text"
      value = "dynamic"
    },
    {
      name  = "lease_time_hours"
      type  = "integer"
      value = "24"
    }
  ]

  tags = [
    "dhcp",
    "guest-network"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_ip_range.test

  identity = {
    id = "123"
    custom_fields = [
      "range_purpose:text",
      "allocation_type:text",
      "lease_time_hours:integer",
    ]
  }
}
