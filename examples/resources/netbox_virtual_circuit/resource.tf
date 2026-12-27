resource "netbox_provider" "example" {
  name = "Example Provider"
  slug = "example-provider"
}

resource "netbox_provider_network" "example" {
  circuit_provider = netbox_provider.example.id
  name             = "Example EVPN"
}

resource "netbox_provider_account" "example" {
  circuit_provider = netbox_provider.example.id
  account          = "12345"
}

resource "netbox_virtual_circuit_type" "example" {
  name = "EVPN"
  slug = "evpn"
}

resource "netbox_virtual_circuit" "example" {
  cid              = "EVPN-1001"
  provider_network = netbox_provider_network.example.id
  provider_account = netbox_provider_account.example.id
  type             = netbox_virtual_circuit_type.example.id
  status           = "active"
  description      = "Connects the branches with the head office"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "contract"
      type  = "text"
      value = "C-2024-17"
    }
  ]

  tags = [
    "wan"
  ]
}

# A virtual circuit can be a member of a circuit group
resource "netbox_circuit_group" "example" {
  name = "Example Group"
  slug = "example-group"
}

resource "netbox_circuit_group_assignment" "example" {
  group_id    = netbox_circuit_group.example.id
  member_type = "circuits.virtualcircuit"
  member_id   = netbox_virtual_circuit.example.id
}

# Optional: seed owned custom fields during import
import {
  to = netbox_virtual_circuit.example

  identity = {
    id = "123"
    custom_fields = [
      "contract:text",
    ]
  }
}
