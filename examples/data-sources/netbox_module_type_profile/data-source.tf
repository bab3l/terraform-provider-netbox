data "netbox_module_type_profile" "by_id" {
  id = "1"
}

# NetBox comes with some profiles, such as CPU, Memory and Power supply.
data "netbox_module_type_profile" "cpu" {
  name = "CPU"
}

output "cpu_attributes" {
  value = keys(jsondecode(data.netbox_module_type_profile.cpu.schema).properties)
}
