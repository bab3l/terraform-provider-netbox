package netboxversion

import (
	"runtime"
	"sync"
	"weak"

	"github.com/bab3l/go-netbox"
)

// versions maps each API client to the version of the server it talks to
// (weak.Pointer[netbox.APIClient] -> Version). Every provider configuration
// has its own client, so aliases for servers on different NetBox releases do
// not affect each other. The keys are weak, and an entry is removed once its
// client has been garbage collected.
var versions sync.Map

// Register records the version of the server behind client. Registering a
// client again replaces its version. It is safe for concurrent use.
func Register(client *netbox.APIClient, v Version) {
	if client == nil {
		return
	}
	key := weak.Make(client)
	if _, replaced := versions.Swap(key, v); !replaced {
		runtime.AddCleanup(client, func(key weak.Pointer[netbox.APIClient]) { versions.Delete(key) }, key)
	}
}

// Of returns the version of the server behind client, and false when it is
// unknown. Prefer Supports or Require, which define what unknown means.
func Of(client *netbox.APIClient) (Version, bool) {
	if client == nil {
		return Version{}, false
	}
	v, ok := versions.Load(weak.Make(client))
	if !ok {
		return Version{}, false
	}
	return v.(Version), true
}
