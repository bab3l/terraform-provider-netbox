resource "netbox_module_type_profile" "line_card" {
  name        = "Line card"
  description = "Line cards of modular switches"

  # The attributes that module types with this profile can have
  schema = jsonencode({
    type = "object"
    properties = {
      ports = {
        type        = "integer"
        title       = "Ports"
        description = "Number of front ports"
        minimum     = 1
      }
      speed = {
        type  = "integer"
        title = "Speed (Gbps)"
        enum  = [10, 25, 100, 400]
      }
    }
    required = ["ports"]
  })
}

resource "netbox_manufacturer" "example" {
  name = "Example"
  slug = "example"
}

resource "netbox_module_type" "line_card" {
  manufacturer = netbox_manufacturer.example.id
  model        = "LC-48"
  profile      = netbox_module_type_profile.line_card.id

  attributes = jsonencode({
    ports = 48
    speed = 25
  })
}

import {
  to = netbox_module_type_profile.line_card
  id = "123"
}
