resource "netbox_circuit_type" "test" {
  name        = "Internet Transit"
  slug        = "internet-transit"
  description = "Internet transit circuits"

  # Partial custom fields management
  # Only the custom fields specified here are managed by Terraform
  # Other custom fields set in NetBox are preserved
  custom_fields = [
    {
      name  = "default_speed_tier"
      type  = "text"
      value = "1G"
    },
    {
      name  = "billing_model"
      type  = "text"
      value = "95th-percentile"
    }
  ]

  tags = [
    "circuit-type"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_circuit_type.test

  identity = {
    id = "123"
    custom_fields = [
      "default_speed_tier:text",
      "billing_model:text",
    ]
  }
}
