resource "netbox_custom_object_type" "lease" {
  name = "lease"
  slug = "leases"
}

resource "netbox_custom_object_type_field" "lease" {
  for_each = { host = "text", vlan = "integer", minimum = "integer", maximum = "integer" }

  custom_object_type = netbox_custom_object_type.lease.id
  name               = each.key
  type               = each.value
}

# No two leases have the same host in the same VLAN, whatever its case.
resource "netbox_custom_object_type_constraint" "unique_host" {
  custom_object_type = netbox_custom_object_type.lease.id
  name               = "unique_host"
  fields             = [netbox_custom_object_type_field.lease["host"].id, netbox_custom_object_type_field.lease["vlan"].id]
  case_insensitive   = true
}

# The maximum must be larger than the minimum.
resource "netbox_custom_object_type_constraint" "limits" {
  custom_object_type = netbox_custom_object_type.lease.id
  name               = "limits"
  type               = "check"
  error_message      = "The maximum must be larger than the minimum."
  rule = [{
    field  = netbox_custom_object_type_field.lease["maximum"].id
    lookup = "gt"
    value  = { field = netbox_custom_object_type_field.lease["minimum"].id }
  }]
}
