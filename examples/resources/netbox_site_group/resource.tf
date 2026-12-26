resource "netbox_site_group" "example" {
  name        = "Example Site Group"
  slug        = "example-site-group"
  description = "An example site group created with Terraform"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "business_region"
      type  = "text"
      value = "North America"
    },
    {
      name  = "regional_manager"
      type  = "text"
      value = "Jane Doe"
    },
    {
      name  = "cost_center"
      type  = "text"
      value = "DC-NA-001"
    }
  ]

  tags = [
    "site-group",
    "north-america"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_site_group.example

  identity = {
    id = "123"
    custom_fields = [
      "business_region:text",
      "regional_manager:text",
      "cost_center:text",
    ]
  }
}
