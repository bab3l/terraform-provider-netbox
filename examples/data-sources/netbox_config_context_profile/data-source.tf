data "netbox_config_context_profile" "by_id" {
  id = "1"
}

data "netbox_config_context_profile" "by_name" {
  name = "Time and name servers"
}

resource "netbox_config_context" "example" {
  name    = "Example"
  profile = data.netbox_config_context_profile.by_name.id
  data    = jsonencode({ ntp_servers = ["ntp1.example.com"] })
}
