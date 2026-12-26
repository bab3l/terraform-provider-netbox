resource "netbox_site" "test" {
  name   = "Test Site"
  slug   = "test-site"
  status = "active"
}

resource "netbox_provider" "test" {
  name = "Test Provider"
  slug = "test-provider"
}

resource "netbox_circuit_type" "test" {
  name = "Internet Transit"
  slug = "internet-transit"
}

resource "netbox_circuit" "test" {
  cid              = "CID-12345"
  circuit_provider = netbox_provider.test.id
  type             = netbox_circuit_type.test.id
  status           = "active"
}

resource "netbox_circuit_termination" "test_a" {
  circuit          = netbox_circuit.test.id
  term_side        = "A"
  termination_type = "dcim.site"
  termination_id   = netbox_site.test.id
  port_speed       = 1000000 # 1 Gbps
  description      = "Datacenter A termination"

  # Partial custom fields management
  # Manage specific custom fields while preserving others in NetBox
  custom_fields = [
    {
      name  = "demarcation_point"
      type  = "text"
      value = "DC-A-MMR-RACK-42"
    },
    {
      name  = "cross_connect_id"
      type  = "text"
      value = "XC-2024-001"
    }
  ]

  tags = [
    "datacenter-a",
    "primary"
  ]
}

# The other side attaches to a provider network
resource "netbox_provider_network" "test" {
  name             = "Test Provider Network"
  circuit_provider = netbox_provider.test.id
}

resource "netbox_circuit_termination" "test_z" {
  circuit          = netbox_circuit.test.id
  term_side        = "Z"
  termination_type = "circuits.providernetwork"
  termination_id   = netbox_provider_network.test.id
}

# Optional: seed owned custom fields during import
import {
  to = netbox_circuit_termination.test_a
  identity = {
    id = "123"
    custom_fields = [
      "demarcation_point:text",
      "cross_connect_id:text",
    ]
  }
}
