resource "netbox_wireless_lan_group" "test" {
  name        = "Test WLAN Group"
  slug        = "test-wlan-group"
  description = "Group for organizing wireless LANs by location"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "location_type"
      type  = "text"
      value = "office"
    },
    {
      name  = "coverage_area"
      type  = "text"
      value = "Building A"
    },
    {
      name  = "ap_count"
      type  = "integer"
      value = "12"
    }
  ]

  tags = [
    "wlan-group",
    "office"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_wireless_lan_group.test

  identity = {
    id = "123"
    custom_fields = [
      "location_type:text",
      "coverage_area:text",
      "ap_count:integer",
    ]
  }
}
