resource "netbox_config_context_profile" "servers" {
  name        = "Time and name servers"
  description = "What every site has to define"

  # What the data of config contexts with this profile must look like
  schema = jsonencode({
    type = "object"
    properties = {
      ntp_servers = {
        type  = "array"
        items = { type = "string" }
      }
      dns_servers = {
        type  = "array"
        items = { type = "string", format = "ipv4" }
      }
    }
    required = ["ntp_servers"]
  })
}

resource "netbox_config_context" "defaults" {
  name    = "Defaults"
  profile = netbox_config_context_profile.servers.id

  data = jsonencode({
    ntp_servers = ["ntp1.example.com", "ntp2.example.com"]
    dns_servers = ["192.0.2.53"]
  })
}

import {
  to = netbox_config_context_profile.servers
  id = "123"
}
