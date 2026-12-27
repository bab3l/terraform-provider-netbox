# Look up a cooling feed by ID
data "netbox_cooling_feed" "by_id" {
  id = "123"
}

# Look up a cooling feed by name. Names are only unique within a cooling source.
data "netbox_cooling_feed" "by_name" {
  name              = "Rack 1 loop"
  cooling_source_id = 42
}

output "cooling_feed_rack" {
  value = data.netbox_cooling_feed.by_name.rack
}
