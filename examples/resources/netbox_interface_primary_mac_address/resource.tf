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

resource "netbox_device" "example" {
  name        = "example-device"
  device_type = netbox_device_type.example.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id
}

resource "netbox_interface" "eth0" {
  device = netbox_device.example.id
  name   = "eth0"
  type   = "1000base-t"
}

resource "netbox_mac_address" "eth0" {
  mac_address          = "00:1B:44:11:3A:B7"
  assigned_object_type = "dcim.interface"
  assigned_object_id   = netbox_interface.eth0.id
}

resource "netbox_interface_primary_mac_address" "eth0" {
  interface           = netbox_interface.eth0.id
  primary_mac_address = netbox_mac_address.eth0.id
}
