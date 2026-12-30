resource "netbox_custom_object_type" "dhcp_scope" {
  name                = "dhcp_scope"
  slug                = "dhcp-scopes"
  verbose_name_plural = "DHCP scopes"
  description         = "Address ranges that the DHCP servers hand out"
  group_name          = "DHCP"

  # NetBox deletes all objects of a type with it. Without this, the provider
  # refuses to destroy a type that still has objects.
  # force_destroy = true
}
