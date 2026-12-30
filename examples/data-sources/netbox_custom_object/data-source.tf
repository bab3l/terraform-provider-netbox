data "netbox_custom_object" "office" {
  type = "dhcp-scopes"
  id   = "12"
}

output "lease_time" {
  value = data.netbox_custom_object.office.fields.lease_time
}
