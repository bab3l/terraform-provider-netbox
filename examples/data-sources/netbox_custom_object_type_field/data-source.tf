data "netbox_custom_object_type_field" "lease_time" {
  custom_object_type = "dhcp-scopes"
  name               = "lease_time"
}

output "default_lease_time" {
  value = data.netbox_custom_object_type_field.lease_time.default
}
