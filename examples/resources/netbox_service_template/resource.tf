resource "netbox_service_template" "test" {
  name        = "SSH"
  protocol    = "tcp"
  ports       = [22]
  description = "Standard SSH service template"

  # Partial custom fields management
  # Only specified custom fields are managed, others in NetBox preserved
  custom_fields = [
    {
      name  = "default_monitoring"
      type  = "boolean"
      value = "true"
    },
    {
      name  = "standard_port"
      type  = "integer"
      value = "22"
    },
    {
      name  = "security_category"
      type  = "text"
      value = "remote-access"
    }
  ]

  tags = [
    "service-template",
    "standard",
    "ssh"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_service_template.test

  identity = {
    id = "123"
    custom_fields = [
      "default_monitoring:boolean",
      "standard_port:integer",
      "security_category:text",
    ]
  }
}
