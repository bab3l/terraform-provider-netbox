package testutil

import "fmt"

// TunnelTerminationTargetConfig returns HCL for a device, netbox_device.tt_target,
// for tunnel terminations to attach to (termination_type "dcim.device"), with
// the site, manufacturer, device type and role it needs. All names derive from
// prefix; register their cleanup with RegisterTunnelTerminationTargetCleanup.
//
// NetBox 4.5 made a termination's object mandatory ("termination_id: This field
// cannot be null"), so test terminations always point at a real object. This
// is valid on every NetBox release the provider is tested against.
func TunnelTerminationTargetConfig(prefix string) string {
	return fmt.Sprintf(`
resource "netbox_site" "tt_target" {
  name = "%[1]s-site"
  slug = "%[1]s-site"
}

resource "netbox_manufacturer" "tt_target" {
  name = "%[1]s-mfr"
  slug = "%[1]s-mfr"
}

resource "netbox_device_type" "tt_target" {
  model        = "%[1]s-dt"
  slug         = "%[1]s-dt"
  manufacturer = netbox_manufacturer.tt_target.id
}

resource "netbox_device_role" "tt_target" {
  name  = "%[1]s-role"
  slug  = "%[1]s-role"
  color = "ff0000"
}

resource "netbox_device" "tt_target" {
  name        = "%[1]s-device"
  site        = netbox_site.tt_target.id
  device_type = netbox_device_type.tt_target.id
  role        = netbox_device_role.tt_target.id
}
`, prefix)
}

// RegisterTunnelTerminationTargetCleanup registers cleanup for the objects
// TunnelTerminationTargetConfig(prefix) creates. Cleanups run in reverse
// order, so the device goes before the objects it depends on.
func (c *CleanupResource) RegisterTunnelTerminationTargetCleanup(prefix string) {
	c.RegisterSiteCleanup(prefix + "-site")
	c.RegisterManufacturerCleanup(prefix + "-mfr")
	c.RegisterDeviceTypeCleanup(prefix + "-dt")
	c.RegisterDeviceRoleCleanup(prefix + "-role")
	c.RegisterDeviceCleanup(prefix + "-device")
}
