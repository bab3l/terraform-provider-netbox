// Package plugins lists the resources and data sources for NetBox plugins. Each plugin is a
// package below this one, on top of what they share in pluginapi. The rest of the
// provider only uses this list.
package plugins

import (
	"github.com/bab3l/terraform-provider-netbox/internal/plugins/customobjects"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources returns the resources of every supported plugin.
func Resources() []func() resource.Resource {
	return customobjects.Resources()
}

// OutdatedWorker reports whether an error 500 comes from a worker process of
// NetBox that doesn't know yet what another one changed in a plugin.
func OutdatedWorker(body string) bool {
	return customobjects.OutdatedWorker(body)
}

// DataSources returns the data sources of every supported plugin.
func DataSources() []func() datasource.DataSource {
	return customobjects.DataSources()
}
