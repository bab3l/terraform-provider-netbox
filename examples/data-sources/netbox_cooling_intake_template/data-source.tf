# Look up a cooling intake template by ID
data "netbox_cooling_intake_template" "by_id" {
  id = "123"
}

# Look up a cooling intake template by name. Names are only unique within a device type.
data "netbox_cooling_intake_template" "by_name" {
  name           = "facility-supply"
  device_type_id = 42
}

output "cooling_intake_template_type" {
  value = data.netbox_cooling_intake_template.by_name.type
}
