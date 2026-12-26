resource "netbox_rir" "test" {
  name        = "Test RIR"
  slug        = "test-rir"
  description = "Regional Internet Registry for testing"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "registry_region"
      type  = "text"
      value = "North America"
    },
    {
      name  = "contact_email"
      type  = "text"
      value = "admin@test-rir.org"
    },
    {
      name  = "whois_server"
      type  = "text"
      value = "whois.test-rir.org"
    }
  ]

  tags = [
    "rir",
    "test-registry"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_rir.test

  identity = {
    id = "123"
    custom_fields = [
      "registry_region:text",
      "contact_email:text",
      "whois_server:text",
    ]
  }
}
