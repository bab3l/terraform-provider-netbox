resource "netbox_platform" "debian" {
  name = "Debian"
  slug = "debian"
}

resource "netbox_virtual_machine_type" "small" {
  name             = "Small"
  slug             = "small"
  default_platform = netbox_platform.debian.id
  default_vcpus    = 2
  default_memory   = 4096
}

resource "netbox_site" "dc1" {
  name = "DC1"
  slug = "dc1"
}

# NetBox gives it the platform and vCPUs of the type.
resource "netbox_virtual_machine" "web" {
  name                 = "web-1"
  site                 = netbox_site.dc1.id
  virtual_machine_type = netbox_virtual_machine_type.small.id
  memory               = 8192
}
