# Example: Basic route target
resource "netbox_route_target" "example" {
  name = "65000:100"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "rt_type"
      type  = "text"
      value = "import-export"
    }
  ]

  tags = [
    "route-target"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_route_target.example

  identity = {
    id = "123"
    custom_fields = [
      "rt_type:text",
    ]
  }
}

# Example: Route target with description
resource "netbox_route_target" "export" {
  name        = "65000:200"
  description = "Export route target for customer VRF"
  comments    = "Used for BGP VPN export"

  # Partial custom fields management
  custom_fields = [
    {
      name  = "rt_type"
      type  = "text"
      value = "export-only"
    },
    {
      name  = "customer_id"
      type  = "text"
      value = "CUST-12345"
    }
  ]

  tags = [
    "export",
    "customer"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_route_target.export

  identity = {
    id = "124"
    custom_fields = [
      "rt_type:text",
      "customer_id:text",
    ]
  }
}

# Example: Route target with tenant association
resource "netbox_tenant" "example" {
  name = "Example Tenant"
  slug = "example-tenant"
}

resource "netbox_route_target" "tenant_rt" {
  name        = "65001:100"
  tenant      = netbox_tenant.example.id
  description = "Route target for tenant VRF"

  # Partial custom fields management
  custom_fields = [
    {
      name  = "rt_type"
      type  = "text"
      value = "tenant-specific"
    },
    {
      name  = "isolation_level"
      type  = "text"
      value = "high"
    }
  ]

  tags = [
    "tenant",
    "isolated"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_route_target.tenant_rt

  identity = {
    id = "125"
    custom_fields = [
      "rt_type:text",
      "isolation_level:text",
    ]
  }
}
