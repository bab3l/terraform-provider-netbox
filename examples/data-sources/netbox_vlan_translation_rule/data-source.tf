# Look up a VLAN translation rule by ID
data "netbox_vlan_translation_rule" "by_id" {
  id = "123"
}

# Look up a VLAN translation rule by policy and local VLAN ID
data "netbox_vlan_translation_rule" "by_local_vid" {
  policy    = "customer-a"
  local_vid = 100
}

output "remote_vlan_id" {
  value = data.netbox_vlan_translation_rule.by_local_vid.remote_vid
}
