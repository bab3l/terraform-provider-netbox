data "netbox_virtual_machine_type" "by_slug" {
  slug = "small"
}

data "netbox_virtual_machine_type" "by_id" {
  id = "123"
}

output "default_memory" {
  value = data.netbox_virtual_machine_type.by_slug.default_memory
}
