# Look up a cooling intake by ID
data "netbox_cooling_intake" "by_id" {
  id = "123"
}

# Look up a cooling intake by name. Names are only unique within a device.
data "netbox_cooling_intake" "by_name" {
  name      = "supply"
  device_id = 42
}

output "cooling_intake_cooling_outflow_id" {
  value = data.netbox_cooling_intake.by_name.cooling_outflow_id
}
