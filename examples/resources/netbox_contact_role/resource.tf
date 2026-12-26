# Example: Basic contact role
resource "netbox_contact_role" "technical" {
  name        = "Technical"
  slug        = "technical"
  description = "Technical point of contact for system operations"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "response_time_sla"
      type  = "text"
      value = "4 hours"
    },
    {
      name  = "role_priority"
      type  = "text"
      value = "high"
    },
    {
      name  = "escalation_required"
      type  = "boolean"
      value = "true"
    }
  ]

  tags = [
    "contact-role",
    "technical"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_contact_role.technical

  identity = {
    id = "123"
    custom_fields = [
      "response_time_sla:text",
      "role_priority:text",
      "escalation_required:boolean",
    ]
  }
}

# Example: Contact role with description
resource "netbox_contact_role" "administrative" {
  name        = "Administrative"
  slug        = "administrative"
  description = "Administrative and management contacts"
}

# Example: Contact role for billing
resource "netbox_contact_role" "billing" {
  name        = "Billing"
  slug        = "billing"
  description = "Billing and finance contacts"
}

# Example: Contact role for emergency
resource "netbox_contact_role" "emergency" {
  name        = "Emergency"
  slug        = "emergency"
  description = "Emergency and on-call contacts"
}

# Example: Contact role with tags
resource "netbox_contact_role" "with_tags" {
  name        = "Support"
  slug        = "support"
  description = "Customer support contacts"
  tags        = ["customer-facing"]
}
