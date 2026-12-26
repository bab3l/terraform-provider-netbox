resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_power_panel" "test" {
  name = "Test Power Panel"
  site = netbox_site.test.id

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "panel_voltage"
      type  = "integer"
      value = "208"
    },
    {
      name  = "panel_amperage"
      type  = "integer"
      value = "200"
    },
    {
      name  = "panel_type"
      type  = "text"
      value = "3-phase"
    },
    {
      name  = "breaker_count"
      type  = "integer"
      value = "42"
    }
  ]

  tags = [
    "electrical-panel",
    "datacenter-power"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_power_panel.test

  identity = {
    id = "123"
    custom_fields = [
      "panel_voltage:integer",
      "panel_amperage:integer",
      "panel_type:text",
      "breaker_count:integer",
    ]
  }
}
