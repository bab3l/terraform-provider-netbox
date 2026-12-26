resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_device_role" "test" {
  name  = "Patch Panel Role"
  slug  = "patch-panel-role"
  color = "cccccc"
}

resource "netbox_manufacturer" "test" {
  name = "Test Manufacturer"
  slug = "test-manufacturer"
}

resource "netbox_device_type" "test" {
  model        = "Patch Panel Model"
  slug         = "patch-panel-model"
  manufacturer = netbox_manufacturer.test.id
  u_height     = 1
}

resource "netbox_device" "test" {
  name        = "test-patch-panel-1"
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
  status      = "active"
}

resource "netbox_rear_port" "test" {
  name      = "Rear Port 1"
  device    = netbox_device.test.id
  type      = "8p8c"
  positions = 1
}

resource "netbox_front_port" "test" {
  name        = "Front Port 1"
  device      = netbox_device.test.id
  type        = "8p8c"
  description = "Front-facing patch port"

  rear_ports = [
    {
      position           = 1
      rear_port          = netbox_rear_port.test.id
      rear_port_position = 1
    }
  ]

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "patch_label"
      type  = "text"
      value = "PP-001-P1"
    },
    {
      name  = "port_assignment"
      type  = "text"
      value = "server-vlan-100"
    }
  ]

  tags = [
    "patch-panel",
    "front-port"
  ]
}

# A front port with several positions. Requires NetBox 4.5 or later.
resource "netbox_rear_port" "mpo" {
  name      = "Rear Port MPO"
  device    = netbox_device.test.id
  type      = "mpo"
  positions = 12
}

resource "netbox_front_port" "duplex" {
  name      = "Front Port LC 1"
  device    = netbox_device.test.id
  type      = "lc"
  positions = 2

  rear_ports = [
    { position = 1, rear_port = netbox_rear_port.mpo.id, rear_port_position = 1 },
    { position = 2, rear_port = netbox_rear_port.mpo.id, rear_port_position = 12 },
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_front_port.test
  identity = {
    id = "123"
    custom_fields = [
      "patch_label:text",
      "port_assignment:text",
    ]
  }
}
