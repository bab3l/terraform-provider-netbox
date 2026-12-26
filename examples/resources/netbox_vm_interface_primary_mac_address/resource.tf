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

resource "netbox_vm_interface" "eth0" {
  virtual_machine = netbox_virtual_machine.example.id
  name            = "eth0"
}

resource "netbox_mac_address" "eth0" {
  mac_address          = "00:1B:44:11:3A:B7"
  assigned_object_type = "virtualization.vminterface"
  assigned_object_id   = netbox_vm_interface.eth0.id
}

resource "netbox_vm_interface_primary_mac_address" "eth0" {
  interface           = netbox_vm_interface.eth0.id
  primary_mac_address = netbox_mac_address.eth0.id
}
