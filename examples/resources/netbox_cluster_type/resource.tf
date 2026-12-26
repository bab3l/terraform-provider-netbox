resource "netbox_cluster_type" "test" {
  name        = "Test Cluster Type"
  slug        = "test-cluster-type"
  description = "VMware vSphere cluster type"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "platform_vendor"
      type  = "text"
      value = "VMware"
    },
    {
      name  = "platform_type"
      type  = "text"
      value = "vSphere"
    },
    {
      name  = "default_overcommit_ratio"
      type  = "decimal"
      value = "2.0"
    }
  ]

  tags = [
    "cluster-type",
    "vmware"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_cluster_type.test

  identity = {
    id = "123"
    custom_fields = [
      "platform_vendor:text",
      "platform_type:text",
      "default_overcommit_ratio:decimal",
    ]
  }
}
