resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_location" "test" {
  name        = "Test Location"
  slug        = "test-location"
  site        = netbox_site.test.id
  description = "Server room location"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "floor"
      type  = "integer"
      value = "2"
    },
    {
      name  = "room_number"
      type  = "text"
      value = "SR-201"
    },
    {
      name  = "access_level"
      type  = "text"
      value = "restricted"
    }
  ]

  tags = [
    "server-room",
    "restricted-access"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_location.test

  identity = {
    id = "123"
    custom_fields = [
      "floor:integer",
      "room_number:text",
      "access_level:text",
    ]
  }
}
