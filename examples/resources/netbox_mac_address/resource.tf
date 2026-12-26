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

# MAC address assigned to a device interface
resource "netbox_mac_address" "eth0" {
  mac_address          = "00:1B:44:11:3A:B7"
  assigned_object_type = "dcim.interface"
  assigned_object_id   = netbox_interface.eth0.id
  description          = "Onboard port 1"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "vendor"
      type  = "text"
      value = "Example Networks"
    }
  ]

  tags = [
    "onboard"
  ]
}

# Make it the interface's primary MAC address
resource "netbox_interface_primary_mac_address" "eth0" {
  interface           = netbox_interface.eth0.id
  primary_mac_address = netbox_mac_address.eth0.id
}

resource "netbox_cluster_type" "example" {
  name = "Example Cluster Type"
  slug = "example-cluster-type"
}

resource "netbox_cluster" "example" {
  name = "Example Cluster"
  type = netbox_cluster_type.example.id
}

resource "netbox_virtual_machine" "example" {
  name    = "example-vm"
  cluster = netbox_cluster.example.id
}

# MAC address assigned to a VM interface
resource "netbox_vm_interface" "vm_eth0" {
  virtual_machine = netbox_virtual_machine.example.id
  name            = "eth0"
}

resource "netbox_mac_address" "vm_eth0" {
  mac_address          = "00:50:56:A1:B2:C3"
  assigned_object_type = "virtualization.vminterface"
  assigned_object_id   = netbox_vm_interface.vm_eth0.id
}

# Optional: seed owned custom fields during import
import {
  to = netbox_mac_address.eth0

  identity = {
    id = "123"
    custom_fields = [
      "vendor:text",
    ]
  }
}
