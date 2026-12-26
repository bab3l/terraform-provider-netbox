data "netbox_circuit_group_assignment" "example" {
  id = "456"
}

# The assigned object: a circuits.circuit or circuits.virtualcircuit
output "assignment_member_type" {
  value = data.netbox_circuit_group_assignment.example.member_type
}

output "assignment_member_id" {
  value = data.netbox_circuit_group_assignment.example.member_id
}

output "assignment_group" {
  value = data.netbox_circuit_group_assignment.example.group_name
}

output "assignment_priority" {
  value = data.netbox_circuit_group_assignment.example.priority
}
