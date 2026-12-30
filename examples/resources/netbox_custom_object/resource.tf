resource "netbox_ip_range" "office" {
  start_address = "10.0.0.10/24"
  end_address   = "10.0.0.20/24"
}

# A type that the same configuration manages. The object needs the fields to
# exist, so it depends on them.
resource "netbox_custom_object" "office" {
  type = netbox_custom_object_type.dhcp_scope.id
  fields = {
    name        = "office"
    range       = netbox_ip_range.office.id
    lease_time  = 3600
    dns_servers = ["10.0.0.2", "10.0.0.3"]
  }
  depends_on = [netbox_custom_object_type_field.dhcp_scope]
}

resource "netbox_custom_object_type" "dhcp_scope" {
  name = "dhcp_scope"
  slug = "dhcp-scopes"
}

resource "netbox_custom_object_type_field" "dhcp_scope" {
  for_each = {
    name        = { type = "text", primary = true }
    lease_time  = { type = "integer" }
    dns_servers = { type = "array", array_element_type = "text" }
    range       = { type = "object", related_object_type = "ipam.iprange" }
  }

  custom_object_type  = netbox_custom_object_type.dhcp_scope.id
  name                = each.key
  type                = each.value.type
  primary             = try(each.value.primary, false)
  array_element_type  = try(each.value.array_element_type, null)
  related_object_type = try(each.value.related_object_type, null)
}

# A type that was defined in the NetBox UI, by its slug.
resource "netbox_custom_object" "certificate" {
  type = "certificates"
  fields = {
    domain  = "example.com"
    expires = "2027-06-30"
  }
}
