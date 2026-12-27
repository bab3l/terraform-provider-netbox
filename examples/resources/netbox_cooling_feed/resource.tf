resource "netbox_site" "example" {
  name = "Example Site"
  slug = "example-site"
}

resource "netbox_rack" "example" {
  name = "Rack 1"
  site = netbox_site.example.id
}

resource "netbox_cooling_source" "chiller" {
  name             = "Chiller 1"
  site             = netbox_site.example.id
  type             = "chiller"
  status           = "active"
  fluid_type       = "water"
  cooling_capacity = 350
}

# The supply and return loop from the chiller to the rack
resource "netbox_cooling_feed" "rack1" {
  name             = "Rack 1 loop"
  cooling_source   = netbox_cooling_source.chiller.id
  rack             = netbox_rack.example.id
  status           = "active"
  cooling_capacity = 40
  max_flow         = 60
  max_flow_unit    = "lpm"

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
  to = netbox_cooling_feed.rack1

  identity = {
    id = "123"
    custom_fields = [
      "asset_owner:text",
    ]
  }
}
