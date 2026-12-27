resource "netbox_cluster_type" "example" {
  name = "Example Cluster Type"
  slug = "example-cluster-type"
}

resource "netbox_cluster" "example" {
  name = "example-cluster"
  type = netbox_cluster_type.example.id
}

resource "netbox_virtual_machine" "example" {
  name    = "web-server-1"
  cluster = netbox_cluster.example.id
}

resource "netbox_virtual_machine" "db" {
  name    = "db-server-1"
  cluster = netbox_cluster.example.id
}

# Example: Basic virtual disk
resource "netbox_virtual_disk" "root" {
  virtual_machine = netbox_virtual_machine.example.id
  name            = "disk0"
  size            = "50000" # MB
}

# Optional: seed owned custom fields during import
import {
  to = netbox_virtual_disk.root

  identity = {
    id = "123"
    custom_fields = [
      "disk_tier:text",
      "iops_limit:integer",
    ]
  }
}

# Example: Virtual disk with description
resource "netbox_virtual_disk" "data" {
  virtual_machine = netbox_virtual_machine.example.id
  name            = "disk1"
  size            = "500000"
  description     = "Primary data disk for application storage"
}

# Example: Multiple disks for a VM
resource "netbox_virtual_disk" "os" {
  virtual_machine = netbox_virtual_machine.db.id
  name            = "os-disk"
  size            = "100000"
  description     = "Operating system disk"
}

resource "netbox_virtual_disk" "db_data" {
  virtual_machine = netbox_virtual_machine.db.id
  name            = "data-disk"
  size            = "2000000"
  description     = "Database data files"
}

resource "netbox_virtual_disk" "db_logs" {
  virtual_machine = netbox_virtual_machine.db.id
  name            = "log-disk"
  size            = "500000"
  description     = "Database transaction logs"
}
