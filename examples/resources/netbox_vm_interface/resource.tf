resource "netbox_cluster_type" "test" {
  name = "Test Cluster Type"
  slug = "test-cluster-type"
}

resource "netbox_cluster" "test" {
  name = "Test Cluster"
  type = netbox_cluster_type.test.id
}

resource "netbox_virtual_machine" "test" {
  name    = "Test VM"
  cluster = netbox_cluster.test.id
}

resource "netbox_vm_interface" "test" {
  name            = "eth0"
  virtual_machine = netbox_virtual_machine.test.id

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "interface_role"
      type  = "text"
      value = "frontend"
    },
    {
      name  = "mtu_override"
      type  = "integer"
      value = "9000"
    }
  ]
}

# VM interface linked using VM ID
resource "netbox_vm_interface" "test_by_id" {
  name            = "eth1"
  virtual_machine = netbox_virtual_machine.test.id
}

# Optional: seed owned custom fields during import
import {
  to = netbox_vm_interface.test
  identity = {
    id = "123"
    custom_fields = [
      "interface_role:text",
      "mtu_override:integer",
    ]
  }
}
