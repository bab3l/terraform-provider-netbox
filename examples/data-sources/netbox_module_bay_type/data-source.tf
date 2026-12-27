data "netbox_manufacturer" "acme" {
  slug = "acme"
}

# Slugs and names are only unique within a manufacturer.
data "netbox_module_bay_type" "by_slug" {
  slug            = "line-card-slot"
  manufacturer_id = data.netbox_manufacturer.acme.id
}

data "netbox_module_bay_type" "by_id" {
  id = "123"
}

output "module_bay_type_color" {
  value = data.netbox_module_bay_type.by_slug.color
}
