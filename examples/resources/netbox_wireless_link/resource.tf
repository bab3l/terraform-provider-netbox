# Two devices with wireless interfaces to link
resource "netbox_site" "example" {
  name = "Example Site"
  slug = "example-site"
}

resource "netbox_manufacturer" "example" {
  name = "Example Manufacturer"
  slug = "example-manufacturer"
}

resource "netbox_device_type" "example" {
  manufacturer = netbox_manufacturer.example.id
  model        = "Example Model"
  slug         = "example-model"
}

resource "netbox_device_role" "example" {
  name = "Example Role"
  slug = "example-role"
}

resource "netbox_device" "device_a" {
  name        = "device-a"
  device_type = netbox_device_type.example.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id
}

resource "netbox_device" "device_b" {
  name        = "device-b"
  device_type = netbox_device_type.example.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id
}

resource "netbox_interface" "device_a" {
  count  = 4
  device = netbox_device.device_a.id
  name   = "wlan${count.index}"
  type   = "ieee802.11ac"
}

resource "netbox_interface" "device_b" {
  count  = 4
  device = netbox_device.device_b.id
  name   = "wlan${count.index}"
  type   = "ieee802.11ac"
}

resource "netbox_tenant" "example" {
  name = "Example Tenant"
  slug = "example-tenant"
}

# Basic wireless link between two interfaces
resource "netbox_wireless_link" "example" {
  interface_a = netbox_interface.device_a[0].id
  interface_b = netbox_interface.device_b[0].id
}

# Wireless link with SSID and status
resource "netbox_wireless_link" "with_ssid" {
  interface_a = netbox_interface.device_a[1].id
  interface_b = netbox_interface.device_b[1].id
  ssid        = "MyNetwork"
  status      = "connected"
  description = "Point-to-point wireless link"
}

# Wireless link with authentication
resource "netbox_wireless_link" "with_auth" {
  interface_a = netbox_interface.device_a[2].id
  interface_b = netbox_interface.device_b[2].id
  ssid        = "SecureLink"
  status      = "connected"
  auth_type   = "wpa-personal"
  auth_cipher = "aes"
  auth_psk    = "mysecretpassword"
  description = "Secure wireless link"
}

# Wireless link with distance and all options
resource "netbox_wireless_link" "complete" {
  interface_a   = netbox_interface.device_a[3].id
  interface_b   = netbox_interface.device_b[3].id
  ssid          = "LongRangeLink"
  status        = "connected"
  tenant        = netbox_tenant.example.id
  auth_type     = "wpa-enterprise"
  auth_cipher   = "aes"
  distance      = 5.2
  distance_unit = "km"
  description   = "Long-range point-to-point wireless link"
  comments      = "This link spans across two buildings."

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "frequency_band"
      type  = "text"
      value = "5GHz"
    },
    {
      name  = "link_capacity"
      type  = "text"
      value = "1Gbps"
    },
    {
      name  = "signal_strength"
      type  = "text"
      value = "-65dBm"
    },
    {
      name  = "redundancy_enabled"
      type  = "boolean"
      value = "false"
    }
  ]

  tags = [
    "production"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_wireless_link.complete

  identity = {
    id = "123"
    custom_fields = [
      "frequency_band:text",
      "link_capacity:text",
      "signal_strength:text",
      "redundancy_enabled:boolean",
    ]
  }
}
