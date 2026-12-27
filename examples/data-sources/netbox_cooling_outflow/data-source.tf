# Look up a cooling outflow by ID
data "netbox_cooling_outflow" "by_id" {
  id = "123"
}

# Look up a cooling outflow by name. Names are only unique within a device.
data "netbox_cooling_outflow" "by_name" {
  name      = "server-supply-1"
  device_id = 42
}

output "cooling_outflow_cooling_intake_id" {
  value = data.netbox_cooling_outflow.by_name.cooling_intake_id
}
