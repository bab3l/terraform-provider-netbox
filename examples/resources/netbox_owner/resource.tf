resource "netbox_owner_group" "network" {
  name = "Network teams"
}

data "netbox_user" "alice" {
  username = "alice"
}

resource "netbox_owner" "core" {
  name        = "Core network"
  group       = netbox_owner_group.network.id
  description = "Runs the core network"

  # The members are users and user groups
  user_ids       = [data.netbox_user.alice.id]
  user_group_ids = [12]
}

# Most objects have an owner
resource "netbox_site" "example" {
  name  = "Example Site"
  slug  = "example-site"
  owner = netbox_owner.core.id
}
