resource "netbox_cluster_type" "test" {
  name = "Test Cluster Type"
  slug = "test-cluster-type"
}

resource "netbox_region" "test" {
  name = "Test Region"
  slug = "test-region"
}

resource "netbox_cluster" "test" {
  name        = "Test Cluster"
  type        = netbox_cluster_type.test.id
  scope_type  = "dcim.region" # or dcim.sitegroup, dcim.site, dcim.location
  scope_id    = netbox_region.test.id
  description = "Production virtualization cluster"
  comments    = "Primary VMware cluster"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "hypervisor_version"
      type  = "text"
      value = "vSphere 8.0"
    },
    {
      name  = "cluster_nodes"
      type  = "integer"
      value = "4"
    },
    {
      name  = "management_url"
      type  = "text"
      value = "https://vcenter.example.com"
    },
    {
      name  = "ha_enabled"
      type  = "boolean"
      value = "true"
    }
  ]

  tags = [
    "vmware-cluster",
    "production"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_cluster.test
  identity = {
    id = "123"
    custom_fields = [
      "hypervisor_version:text",
      "cluster_nodes:integer",
      "management_url:text",
      "ha_enabled:boolean",
    ]
  }
}
