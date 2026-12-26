resource "netbox_config_template" "test" {
  name          = "Test Config Template"
  template_code = "hostname {{ device.name }}"
}

import {
  to = netbox_config_template.test
  id = "123"
}
