resource "netbox_vlan_translation_policy" "example" {
  name        = "customer-a"
  description = "VLANs at the handover to customer A"

  # NetBox 4.5 and later
  # comments = "Agreed with the customer"

  # NetBox 4.7.1 and later
  # tags = ["wan"]
}

resource "netbox_vlan_translation_rule" "example" {
  policy     = netbox_vlan_translation_policy.example.id
  local_vid  = 100
  remote_vid = 200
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
  name    = "example-router"
  cluster = netbox_cluster.example.id
}

# Interfaces and VM interfaces use the policy
resource "netbox_vm_interface" "example" {
  virtual_machine         = netbox_virtual_machine.example.id
  name                    = "eth0"
  vlan_translation_policy = netbox_vlan_translation_policy.example.id
}
