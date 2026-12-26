# Example: Basic contact
resource "netbox_contact" "basic" {
  name  = "John Doe"
  email = "john.doe@example.com"
}

# Example: Contact with full details
resource "netbox_contact" "full" {
  name        = "Jane Smith"
  title       = "Network Engineer"
  phone       = "+1-555-0100"
  email       = "jane.smith@example.com"
  address     = "123 Main Street, City, Country"
  link        = "https://example.com/jsmith"
  description = "Primary network contact"
  comments    = "Available Mon-Fri, 9am-5pm"
}

# Example: Contact in groups
# More than one group requires NetBox 4.3 or later
resource "netbox_contact_group" "network" {
  name = "Network Team"
  slug = "network-team"
}

resource "netbox_contact_group" "on_call" {
  name = "On Call"
  slug = "on-call"
}

resource "netbox_contact" "in_groups" {
  name   = "Alex Jones"
  email  = "alex.jones@example.com"
  groups = [netbox_contact_group.network.id, netbox_contact_group.on_call.id]
}

# Example: Contact with tags
# Note: netbox_contact resource only supports tags, not custom_fields
resource "netbox_contact" "with_tags" {
  name  = "Bob Wilson"
  email = "bob.wilson@example.com"

  tags = ["primary", "on-call"]
}

import {
  to = netbox_contact.basic
  id = "123"
}
