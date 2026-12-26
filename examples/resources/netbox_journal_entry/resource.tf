resource "netbox_site" "example" {
  name = "Example Site"
  slug = "example-site"
}

resource "netbox_manufacturer" "example" {
  name = "Example Manufacturer"
  slug = "example-manufacturer"
}

resource "netbox_device_type" "example" {
  manufacturer = netbox_manufacturer.example.id
  model        = "Example Model"
  slug         = "example-model"
}

resource "netbox_device_role" "example" {
  name = "Example Role"
  slug = "example-role"
}

resource "netbox_device" "example" {
  name        = "example-device"
  device_type = netbox_device_type.example.id
  role        = netbox_device_role.example.id
  site        = netbox_site.example.id
}

# Create a journal entry for a site
resource "netbox_journal_entry" "site_update" {
  assigned_object_type = "dcim.site"
  assigned_object_id   = netbox_site.example.id
  kind                 = "info"
  comments             = "Site configuration updated for Q4 deployment."
}

# Journal entry with warning status
resource "netbox_journal_entry" "maintenance_notice" {
  assigned_object_type = "dcim.device"
  assigned_object_id   = netbox_device.example.id
  kind                 = "warning"
  comments             = "Scheduled maintenance window: 2024-01-15 02:00-04:00 UTC"
}

# Optional: seed owned custom fields during import
import {
  to = netbox_journal_entry.site_update

  identity = {
    id = "123"
    custom_fields = [
      "ticket_id:text",
      "change_window:text",
    ]
  }
}
