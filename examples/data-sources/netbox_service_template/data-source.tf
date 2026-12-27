# Look up service template by ID
data "netbox_service_template" "by_id" {
  id = "1"
}

# Look up service template by name
data "netbox_service_template" "by_name" {
  name = "HTTP"
}

output "template_id" {
  value = data.netbox_service_template.by_id.id
}

output "template_name" {
  value = data.netbox_service_template.by_id.name
}

# The ports with their protocol, for example ["tcp/80", "tcp/443"]
output "template_port_mappings" {
  value = data.netbox_service_template.by_name.port_mappings
}

output "template_description" {
  value = data.netbox_service_template.by_name.description
}

# Note: Service templates do not support custom fields in NetBox API
output "service_template_note" {
  value       = "Service templates are read-only configuration objects"
  description = "Service templates define port mappings and protocols for services"
}
