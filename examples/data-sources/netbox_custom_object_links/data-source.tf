data "netbox_device" "server" {
  name = "server-01"
}

# The custom objects of every type that refer to the device.
data "netbox_custom_object_links" "server" {
  object_type = "dcim.device"
  object_id   = data.netbox_device.server.id
}

output "links" {
  value = [for link in data.netbox_custom_object_links.server.links : "${link.type}: ${link.display_name} (${link.field})"]
}
