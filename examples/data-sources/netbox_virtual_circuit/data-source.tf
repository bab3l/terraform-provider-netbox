# Look up a virtual circuit by ID
data "netbox_virtual_circuit" "by_id" {
  id = "123"
}

# Look up a virtual circuit by circuit ID
data "netbox_virtual_circuit" "by_cid" {
  cid = "EVPN-1001"
}

# Look up a virtual circuit by circuit ID in one provider network
data "netbox_virtual_circuit" "in_network" {
  cid              = "EVPN-1001"
  provider_network = "Example EVPN"
}

output "virtual_circuit_status" {
  value = data.netbox_virtual_circuit.by_cid.status
}
