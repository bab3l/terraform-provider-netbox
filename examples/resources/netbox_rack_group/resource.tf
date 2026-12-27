resource "netbox_rack_group" "row_1" {
  name        = "Row 1"
  slug        = "row-1"
  description = "First row of the data hall"
}

resource "netbox_site" "dc1" {
  name = "DC1"
  slug = "dc1"
}

resource "netbox_rack" "a1" {
  name  = "A1"
  site  = netbox_site.dc1.id
  group = netbox_rack_group.row_1.id
}
