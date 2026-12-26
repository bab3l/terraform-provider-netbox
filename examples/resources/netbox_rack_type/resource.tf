resource "netbox_manufacturer" "test" {
  name = "Test Manufacturer"
  slug = "test-manufacturer"
}

resource "netbox_rack_type" "test" {
  model        = "Test Rack Type"
  slug         = "test-rack-type"
  manufacturer = netbox_manufacturer.test.id
  width        = 19
  u_height     = 42
}

# Optional: seed owned custom fields during import
import {
  to = netbox_rack_type.test

  identity = {
    id = "123"
    custom_fields = [
      "mounting_type:text",
      "shipping_class:text",
    ]
  }
}
