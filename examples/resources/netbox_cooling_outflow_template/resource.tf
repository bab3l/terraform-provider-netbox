resource "netbox_site" "example" {
  name = "Example Site"
  slug = "example-site"
}

resource "netbox_manufacturer" "example" {
  name = "Example Manufacturer"
  slug = "example-manufacturer"
}

resource "netbox_device_type" "cdu" {
  manufacturer   = netbox_manufacturer.example.id
  model          = "Example CDU"
  slug           = "example-cdu"
  cooling_method = "liquid"
}

resource "netbox_device_role" "example" {
  name = "Example Role"
  slug = "example-role"
}

resource "netbox_cooling_intake_template" "facility" {
  name          = "facility-supply"
  device_type   = netbox_device_type.cdu.id
  type          = "camlock"
  diameter      = 50
  diameter_unit = "mm"
  max_flow      = 120
  max_flow_unit = "lpm"
}

resource "netbox_cooling_outflow_template" "server" {
  count = 4

  name           = "server-supply-${count.index + 1}"
  device_type    = netbox_device_type.cdu.id
  type           = "uqd"
  cooling_intake = netbox_cooling_intake_template.facility.id
}

# NetBox copies the templates when it creates the device
resource "netbox_device" "cdu" {
  name        = "cdu-1"
  device_type = netbox_device_type.cdu.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id

  depends_on = [netbox_cooling_outflow_template.server]
}
