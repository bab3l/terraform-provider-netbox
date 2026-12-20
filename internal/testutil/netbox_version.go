package testutil

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	serverVersionOnce  sync.Once
	serverVersionMajor int
	serverVersionMinor int
	serverVersionErr   string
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
		var ok bool
		serverVersionMajor, serverVersionMinor, ok = parseMajorMinor(version)
		if !ok {
			serverVersionErr = "unrecognised netbox-version " + strconv.Quote(version)
		}
	})
	if serverVersionErr != "" {
		t.Fatalf("Could not read the NetBox version from /api/status/: %s", serverVersionErr)
	}
	return serverVersionMajor > major || (serverVersionMajor == major && serverVersionMinor >= minor)
}

// parseMajorMinor extracts major and minor from versions such as "4.5.10",
// "4.5" or "4.5.0-beta1".
func parseMajorMinor(version string) (int, int, bool) {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(strings.SplitN(parts[1], "-", 2)[0])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return major, minor, true
}
