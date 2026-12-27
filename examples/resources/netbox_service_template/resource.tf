resource "netbox_service_template" "test" {
  name          = "SSH"
  port_mappings = ["tcp/22"]
  description   = "Standard SSH service template"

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

# Several protocols require NetBox 4.7 or later
resource "netbox_service_template" "dns" {
  name          = "DNS"
  port_mappings = ["tcp/53", "udp/53"]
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
