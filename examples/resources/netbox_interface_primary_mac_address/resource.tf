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
