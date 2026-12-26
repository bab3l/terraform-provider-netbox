resource "netbox_provider" "test" {
  name = "Test Provider"
  slug = "test-provider"
}

resource "netbox_provider_account" "test" {
  name             = "Test Account"
  account          = "1234567890"
  circuit_provider = netbox_provider.test.id
  description      = "Main provider account for datacenter services"
  comments         = "Primary account with billing contact"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "account_manager"
      type  = "text"
      value = "John Doe"
    },
    {
      name  = "billing_contact"
      type  = "text"
      value = "billing@example.com"
    },
    {
      name  = "annual_spend"
      type  = "integer"
      value = "250000"
    }
  ]

  tags = [
    "production",
    "primary-account"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_provider_account.test

  identity = {
    id = "123"
    custom_fields = [
      "account_manager:text",
      "billing_contact:text",
      "annual_spend:integer",
    ]
  }
}
