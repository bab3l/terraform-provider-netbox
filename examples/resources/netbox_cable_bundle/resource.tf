resource "netbox_cable_bundle" "conduit_7" {
  name        = "Conduit 7"
  description = "From the meet-me room to row 1"
}

data "netbox_interface" "a" {
  id = "101"
}

data "netbox_interface" "b" {
  id = "102"
}

resource "netbox_cable" "uplink" {
  a_terminations = [{ object_type = "dcim.interface", object_id = data.netbox_interface.a.id }]
  b_terminations = [{ object_type = "dcim.interface", object_id = data.netbox_interface.b.id }]
  bundle         = netbox_cable_bundle.conduit_7.id
}
