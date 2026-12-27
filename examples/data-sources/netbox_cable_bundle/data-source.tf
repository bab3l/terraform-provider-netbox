data "netbox_cable_bundle" "by_name" {
  name = "Conduit 7"
}

data "netbox_cable_bundle" "by_id" {
  id = "123"
}

output "cable_bundle_description" {
  value = data.netbox_cable_bundle.by_name.description
}
