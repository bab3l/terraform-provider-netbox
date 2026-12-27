resource "netbox_prefix" "servers" {
  prefix = "10.20.0.0/24"
}

# The next free address of a prefix
resource "netbox_available_ip_address" "web" {
  prefix_id   = netbox_prefix.servers.id
  status      = "active"
  dns_name    = "web.example.com"
  description = "Web server"
}

# Several addresses at once: each gets a different one
resource "netbox_available_ip_address" "workers" {
  count       = 3
  prefix_id   = netbox_prefix.servers.id
  description = "Worker ${count.index}"
}

resource "netbox_ip_range" "dhcp" {
  # Addresses from the range get the prefix length of the range
  start_address = "10.20.1.100/24"
  end_address   = "10.20.1.200/24"
}

# The next free address of an IP range
resource "netbox_available_ip_address" "printer" {
  ip_range_id = netbox_ip_range.dhcp.id
  description = "Printer"
}

output "web_address" {
  value = netbox_available_ip_address.web.address
}
