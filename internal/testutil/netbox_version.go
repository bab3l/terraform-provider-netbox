package testutil

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
)

var (
	serverVersionOnce sync.Once
	serverVersion     netboxversion.Version
	serverVersionErr  string
)

// NetBoxAtLeast reports whether the NetBox server under test (NETBOX_SERVER_URL)
// is at least major.minor, as reported by /api/status/. The answer is fetched
// once per test binary.
//
// Use it only where NetBox itself behaves differently between releases, so a
// test can assert the behaviour of the release it is running against. Cite the
// NetBox change next to each call.
func NetBoxAtLeast(t *testing.T, major, minor int) bool {
	t.Helper()
	if !acceptanceEnabled() {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	serverVersionOnce.Do(func() {
		client, err := GetSharedClient()
		if err != nil {
			serverVersionErr = err.Error()
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		status, resp, err := client.StatusAPI.StatusRetrieve(ctx).Execute()
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err != nil {
			serverVersionErr = err.Error()
			return
		}
		version, _ := status["netbox-version"].(string)
		if serverVersion, err = netboxversion.Parse(version); err != nil {
			serverVersionErr = err.Error()
		}
	})
	if serverVersionErr != "" {
		t.Fatalf("Could not read the NetBox version from /api/status/: %s", serverVersionErr)
	}
	return serverVersion.AtLeast(netboxversion.Version{Major: major, Minor: minor})
}
