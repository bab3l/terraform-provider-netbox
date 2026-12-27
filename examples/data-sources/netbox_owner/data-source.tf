# Look up an owner by ID
data "netbox_owner" "by_id" {
  id = "123"
}

# Look up an owner by name
data "netbox_owner" "by_name" {
  name = "Core network"
}

output "owner_id" {
  value = data.netbox_owner.by_name.id
}
