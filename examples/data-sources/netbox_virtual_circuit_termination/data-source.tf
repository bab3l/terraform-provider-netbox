# Look up a virtual circuit termination by ID
data "netbox_virtual_circuit_termination" "by_id" {
  id = "123"
}

# Look up a virtual circuit termination by the ID of its interface
data "netbox_virtual_circuit_termination" "by_interface" {
  interface = "42"
}

output "virtual_circuit_id" {
  value = data.netbox_virtual_circuit_termination.by_interface.virtual_circuit
}
