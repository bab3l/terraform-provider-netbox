resource "netbox_provider" "example" {
  name = "Example Provider"
  slug = "example-provider"
}

resource "netbox_provider_network" "example" {
  circuit_provider = netbox_provider.example.id
  name             = "Example EVPN"
}

resource "netbox_virtual_circuit_type" "example" {
  name = "EVPN"
  slug = "evpn"
}

resource "netbox_virtual_circuit" "example" {
  cid              = "EVPN-1001"
  provider_network = netbox_provider_network.example.id
  type             = netbox_virtual_circuit_type.example.id
}

resource "netbox_site" "example" {
  name = "Example Site"
  slug = "example-site"
}

resource "netbox_manufacturer" "example" {
  name = "Example Manufacturer"
  slug = "example-manufacturer"
}

resource "netbox_device_type" "example" {
  manufacturer = netbox_manufacturer.example.id
  model        = "Example Model"
  slug         = "example-model"
}

resource "netbox_device_role" "example" {
  name = "Example Role"
  slug = "example-role"
}

resource "netbox_device" "example" {
  name        = "example-router"
  device_type = netbox_device_type.example.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id
}

# NetBox accepts interfaces of the types virtual, bridge and lag
resource "netbox_interface" "example" {
  device = netbox_device.example.id
  name   = "ge-0/0/0.100"
  type   = "virtual"
}

resource "netbox_virtual_circuit_termination" "example" {
  virtual_circuit = netbox_virtual_circuit.example.id
  interface       = netbox_interface.example.id
  role            = "hub"
  description     = "Head office"

  # Partial custom fields management
  # Only specified custom fields are managed, others preserved
  custom_fields = [
    {
      name  = "handover"
      type  = "text"
      value = "rack 12"
    }
  ]

  tags = [
    "wan"
  ]
}

# Optional: seed owned custom fields during import
import {
  to = netbox_virtual_circuit_termination.example

  identity = {
    id = "123"
    custom_fields = [
      "handover:text",
    ]
  }
}
