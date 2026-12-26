resource "netbox_provider" "test" {
  name     = "Test Provider"
  slug     = "test-provider"
  comments = "Primary internet service provider"

  # Partial custom fields management
  # Only the custom fields specified here are managed by Terraform
  # Other custom fields set in NetBox (e.g., via UI) are preserved
  custom_fields = [
    {
      name  = "account_manager"
      type  = "text"
      value = "Jane Smith"
    },
    {
      name  = "support_phone"
      type  = "text"
      value = "+1-800-555-0123"
    },
    {
      name  = "support_email"
      type  = "text"
      value = "support@testprovider.com"
    }
  ]

  tags = [
    "tier1-provider",
    "production"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_provider.test

  identity = {
    id = "123"
    custom_fields = [
      "account_manager:text",
      "support_phone:text",
      "support_email:text",
    ]
  }
}
