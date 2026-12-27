# Look up a cooling source by ID
data "netbox_cooling_source" "by_id" {
  id = "123"
}

# Look up a cooling source by name. Names are only unique within a site.
data "netbox_cooling_source" "by_name" {
  name    = "Chiller 1"
  site_id = 42
}

output "cooling_source_cooling_capacity" {
  value = data.netbox_cooling_source.by_name.cooling_capacity
}
