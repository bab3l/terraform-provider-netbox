resource "netbox_ip_range" "office" {
  start_address = "10.0.0.10/24"
  end_address   = "10.0.0.20/24"
}

# The type dhcp_scope and its fields are defined in NetBox.
resource "netbox_custom_object" "office" {
  type = "dhcp_scope"
  fields = {
    range       = netbox_ip_range.office.id
    lease_time  = 3600
    dns_servers = ["10.0.0.2", "10.0.0.3"]
  }
}
