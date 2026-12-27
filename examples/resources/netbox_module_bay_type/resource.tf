resource "netbox_manufacturer" "acme" {
  name = "Acme"
  slug = "acme"
}

resource "netbox_module_bay_type" "line_card" {
  name         = "Line card slot"
  slug         = "line-card-slot"
  manufacturer = netbox_manufacturer.acme.id
  color        = "aa1409"
}

resource "netbox_device_type" "chassis" {
  manufacturer = netbox_manufacturer.acme.id
  model        = "Chassis 4"
  slug         = "chassis-4"
}

# The module bays of new devices of this type only accept modules that fit.
resource "netbox_module_bay_template" "slot_1" {
  device_type      = netbox_device_type.chassis.id
  name             = "Slot 1"
  position         = "1"
  module_bay_types = [netbox_module_bay_type.line_card.id]
}

resource "netbox_module_type" "line_card_48" {
  manufacturer     = netbox_manufacturer.acme.id
  model            = "Line card 48"
  module_bay_types = [netbox_module_bay_type.line_card.id]
}
