resource "netbox_site" "example" {
  name = "Example Site"
  slug = "example-site"
}

resource "netbox_location" "example" {
  name = "Plant Room"
  slug = "plant-room"
  site = netbox_site.example.id
}

resource "netbox_cooling_source" "chiller" {
  name             = "Chiller 1"
  site             = netbox_site.example.id
  location         = netbox_location.example.id
  type             = "chiller"
  status           = "active"
  fluid_type       = "water"
  cooling_capacity = 350
  description      = "Chilled water for the data hall"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "asset_owner"
      type  = "text"
      value = "facilities"
    }
  ]

  tags = [
    "liquid-cooling"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_cooling_source.chiller

  identity = {
    id = "123"
    custom_fields = [
      "asset_owner:text",
    ]
  }
}
