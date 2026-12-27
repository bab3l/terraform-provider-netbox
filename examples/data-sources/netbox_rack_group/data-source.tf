data "netbox_rack_group" "by_slug" {
  slug = "row-1"
}

data "netbox_rack_group" "by_id" {
  id = "123"
}

output "rack_group_name" {
  value = data.netbox_rack_group.by_slug.name
}
