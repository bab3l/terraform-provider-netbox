# Look up a VLAN translation policy by ID
data "netbox_vlan_translation_policy" "by_id" {
  id = "123"
}

# Look up a VLAN translation policy by name
data "netbox_vlan_translation_policy" "by_name" {
  name = "customer-a"
}

output "remote_vlan_ids" {
  value = {
    for rule in data.netbox_vlan_translation_policy.by_name.rules : rule.local_vid => rule.remote_vid
  }
}
