data "netbox_custom_object_type" "dhcp_scope" {
  slug = "dhcp-scopes"
}

# The IDs of the fields by name, for example for constraints or imports.
output "field_ids" {
  value = { for field in data.netbox_custom_object_type.dhcp_scope.fields : field.name => field.id }
}
