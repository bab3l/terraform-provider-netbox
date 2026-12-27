# Look up an owner group by ID
data "netbox_owner_group" "by_id" {
  id = "123"
}

# Look up an owner group by name
data "netbox_owner_group" "by_name" {
  name = "Network teams"
}

output "owner_group_id" {
  value = data.netbox_owner_group.by_name.id
}
