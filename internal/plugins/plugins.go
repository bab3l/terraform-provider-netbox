// Package plugins lists the resources for NetBox plugins. Each plugin is a
// package below this one, on top of what they share in pluginapi. The rest of the
// provider only uses this list.
package plugins

import (
	"github.com/bab3l/terraform-provider-netbox/internal/plugins/customobjects"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources returns the resources of every supported plugin.
func Resources() []func() resource.Resource {
	return customobjects.Resources()
}
