resource "netbox_site" "test" {
  name = "Test Site"
  slug = "test-site"
}

resource "netbox_device_role" "test" {
  name    = "Test Role"
  slug    = "test-role"
  color   = "ff0000"
  vm_role = false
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

resource "netbox_device" "test" {
  name        = "Test Device"
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
}

resource "netbox_service" "test" {
  name               = "SSH"
  port_mappings      = ["tcp/22"]
  parent_object_type = "dcim.device"
  parent_object_id   = netbox_device.test.id
  description        = "SSH service for remote administration"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "service_owner"
      type  = "text"
      value = "infrastructure-team"
    },
    {
      name  = "monitoring_enabled"
      type  = "boolean"
      value = "true"
    },
    {
      name  = "access_level"
      type  = "text"
      value = "restricted"
    },
    {
      name  = "backup_service"
      type  = "boolean"
      value = "false"
    }
  ]

  tags = [
    "service",
    "ssh",
    "management"
  ]
}

# A service on an FHRP group (requires NetBox 4.3 or later)
resource "netbox_fhrp_group" "test" {
  protocol = "vrrp2"
  group_id = 10
}

resource "netbox_service" "fhrp" {
  name               = "HTTPS"
  port_mappings      = ["tcp/443"]
  parent_object_type = "ipam.fhrpgroup"
  parent_object_id   = netbox_fhrp_group.test.id
}

# A service with several protocols (requires NetBox 4.7 or later)
resource "netbox_service" "dns" {
  name               = "DNS"
  port_mappings      = ["tcp/53", "udp/53"]
  parent_object_type = "dcim.device"
  parent_object_id   = netbox_device.test.id
}

# Optional: seed owned custom fields during import
import {
  to = netbox_service.test
  identity = {
    id = "123"
    custom_fields = [
      "service_owner:text",
      "monitoring_enabled:boolean",
      "access_level:text",
      "backup_service:boolean",
    ]
  }
}
