resource "netbox_contact" "test" {
  name = "John Doe"
}

resource "netbox_site" "test" {
  name = "Test Site"
  slug = "test-site"
}

resource "netbox_manufacturer" "test" {
  name = "Test Manufacturer"
  slug = "test-manufacturer"
}

resource "netbox_device_type" "test" {
  model        = "Test Model"
  slug         = "test-model"
  manufacturer = netbox_manufacturer.test.id
  u_height     = 1
}

resource "netbox_device_role" "test" {
  name    = "Test Role"
  slug    = "test-role"
  color   = "ff0000"
  vm_role = false
}

resource "netbox_device" "test" {
  name        = "Test Device"
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_contact_role" "test" {
  name = "Admin"
  slug = "admin"
}

resource "netbox_contact_assignment" "test" {
  object_type = "dcim.device"
  object_id   = netbox_device.test.id
  contact_id  = netbox_contact.test.id
  role_id     = netbox_contact_role.test.id
  priority    = "primary"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "notification_method"
      type  = "text"
      value = "email"
    },
    {
      name  = "availability_hours"
      type  = "text"
      value = "24x7"
    },
    {
      name  = "escalation_level"
      type  = "integer"
      value = "1"
    }
  ]

  tags = [
    "contact-assignment",
    "primary"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_contact_assignment.test

  identity = {
    id = "123"
    custom_fields = [
      "notification_method:text",
      "availability_hours:text",
      "escalation_level:integer",
    ]
  }
}
