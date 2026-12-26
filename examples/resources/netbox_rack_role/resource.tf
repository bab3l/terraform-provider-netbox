resource "netbox_rack_role" "test" {
  name        = "Test Rack Role"
  slug        = "test-rack-role"
  color       = "ff0000"
  description = "Server equipment rack role"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "role_type"
      type  = "text"
      value = "compute"
    },
    {
      name  = "equipment_category"
      type  = "text"
      value = "servers"
    },
    {
      name  = "redundancy_level"
      type  = "text"
      value = "n+1"
    }
  ]

  tags = [
    "rack-role",
    "server-equipment"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_rack_role.test

  identity = {
    id = "123"
    custom_fields = [
      "role_type:text",
      "equipment_category:text",
      "redundancy_level:text",
    ]
  }
}
