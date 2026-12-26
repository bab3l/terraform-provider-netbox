resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_manufacturer" "test" {
  name = "Test Manufacturer"
  slug = "test-manufacturer"
}

resource "netbox_device_type" "test" {
  model        = "Test Model"
  slug         = "test-model"
  manufacturer = netbox_manufacturer.test.id
  u_height     = 1
}

resource "netbox_device_role" "test" {
  name  = "Test Role"
  slug  = "test-role"
  color = "ff0000"
}

resource "netbox_cluster_type" "test" {
  name = "Test Cluster Type"
  slug = "test-cluster-type"
}

resource "netbox_cluster" "test" {
  name = "Test Cluster"
  type = netbox_cluster_type.test.id
}

resource "netbox_config_template" "test" {
  name          = "Test Config Template"
  template_code = "{{ device.name }}"
}

resource "netbox_device" "test" {
  name        = "test-device-1"
  device_type = netbox_device_type.test.id
  role        = netbox_device_role.test.id
  site        = netbox_site.test.id
  status      = "active"

  serial    = "1234567890"
  asset_tag = "asset-123"

  cluster         = netbox_cluster.test.id
  config_template = netbox_config_template.test.id

  local_context_data = jsonencode({
    environment = "production"
    role        = "edge"
  })

  # Partial custom fields management (recommended pattern)
  # Only the custom fields specified here are managed by Terraform
  # Other custom fields set in NetBox (via UI, API, or automation) are preserved
  custom_fields = [
    {
      name  = "environment"
      type  = "text"
      value = "production"
    },
    {
      name  = "owner_team"
      type  = "text"
      value = "network-ops"
    }
  ]

  tags = [
    "managed-by-terraform",
    "production"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_device.test

  identity = {
    id = "123"
    custom_fields = [
      "environment:text",
      "owner_team:text",
    ]
  }
}
