data "netbox_custom_object_type_constraint" "limits" {
  custom_object_type = "dhcp-scopes"
  name               = "limits"
}

output "rule" {
  value = data.netbox_custom_object_type_constraint.limits.rule
}
