resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_device_role" "test" {
  name  = "Test Role"
  slug  = "test-role"
  color = "ff0000"
}

resource "netbox_device_type" "test" {
  model        = "Test Model"
  slug         = "test-model"
  manufacturer = netbox_manufacturer.test.id
  u_height     = 1
}

resource "netbox_manufacturer" "test" {
  name = "Test Manufacturer"
  slug = "test-manufacturer"
}

resource "netbox_device" "test" {
  name        = "test-device-1"
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
  status      = "active"
}

resource "netbox_module_bay" "test" {
  name        = "Module Bay 1"
  device      = netbox_device.test.id
  description = "Expansion module slot"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "bay_type"
      type  = "text"
      value = "network-interface"
    },
    {
      name  = "supported_modules"
      type  = "text"
      value = "SFP+, QSFP"
    }
  ]

  tags = [
    "module-bay",
    "expansion-slot"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_module_bay.test

  identity = {
    id = "123"
    custom_fields = [
      "bay_type:text",
      "supported_modules:text",
    ]
  }
}
