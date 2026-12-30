# Scopes with "office" in their name and a lease time of at least an hour.
data "netbox_custom_objects" "office" {
  type = "dhcp-scopes"

  filter {
    name   = "name__ic"
    values = ["office"]
  }

  filter {
    name   = "lease_time__gte"
    values = ["3600"]
  }
}

output "lease_times" {
  value = { for scope in data.netbox_custom_objects.office.objects : scope.display_name => scope.fields.lease_time }
}
