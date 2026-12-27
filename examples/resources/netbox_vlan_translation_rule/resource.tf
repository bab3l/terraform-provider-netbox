resource "netbox_vlan_translation_policy" "example" {
  name = "customer-a"
}

# VLAN 100 here is VLAN 200 at the customer
resource "netbox_vlan_translation_rule" "example" {
  policy      = netbox_vlan_translation_policy.example.id
  local_vid   = 100
  remote_vid  = 200
  description = "Voice"
}
