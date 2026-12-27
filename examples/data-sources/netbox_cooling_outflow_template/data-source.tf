# Look up a cooling outflow template by ID
data "netbox_cooling_outflow_template" "by_id" {
  id = "123"
}

# Look up a cooling outflow template by name. Names are only unique within a device type.
data "netbox_cooling_outflow_template" "by_name" {
  name           = "server-supply-1"
  device_type_id = 42
}

output "cooling_outflow_template_cooling_intake_id" {
  value = data.netbox_cooling_outflow_template.by_name.cooling_intake_id
}
