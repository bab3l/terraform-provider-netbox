resource "netbox_site" "example" {
  name = "Example Site"
  slug = "example-site"
}

resource "netbox_manufacturer" "example" {
  name = "Example Manufacturer"
  slug = "example-manufacturer"
}

resource "netbox_device_type" "cdu" {
  manufacturer   = netbox_manufacturer.example.id
  model          = "Example CDU"
  slug           = "example-cdu"
  cooling_method = "liquid"
}

resource "netbox_device_type" "server" {
  manufacturer   = netbox_manufacturer.example.id
  model          = "Example Server"
  slug           = "example-server"
  cooling_method = "liquid"
}

resource "netbox_device_role" "example" {
  name = "Example Role"
  slug = "example-role"
}

resource "netbox_device" "cdu" {
  name        = "cdu-1"
  device_type = netbox_device_type.cdu.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id
}

resource "netbox_device" "server" {
  name        = "server-1"
  device_type = netbox_device_type.server.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id
}

# The coolant distribution unit (CDU) receives facility water
resource "netbox_cooling_intake" "cdu" {
  name          = "facility-supply"
  device        = netbox_device.cdu.id
  type          = "camlock"
  diameter      = 50
  diameter_unit = "mm"
}

# and supplies the servers
resource "netbox_cooling_outflow" "cdu" {
  name           = "server-supply-1"
  device         = netbox_device.cdu.id
  type           = "uqd"
  cooling_intake = netbox_cooling_intake.cdu.id
}

# Coolant has no cables in NetBox: the intake refers to the outflow that supplies it
resource "netbox_cooling_intake" "server" {
  name            = "supply"
  device          = netbox_device.server.id
  type            = "uqd"
  max_flow        = 1.5
  max_flow_unit   = "lpm"
  cooling_outflow = netbox_cooling_outflow.cdu.id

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
  to = netbox_cooling_intake.server

  identity = {
    id = "123"
    custom_fields = [
      "asset_owner:text",
    ]
  }
}
