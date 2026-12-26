package testutil

import (
	"os"
	"testing"
)

// SkipNetBoxFrom skips an acceptance test on NetBox major.minor and later,
// because the provider doesn't support what it tests there yet. The reason
// names the resource and the NetBox change.
//
// This is only for support that is planned and missing. Remove the call in the
// change that adds the support. Where NetBox itself behaves differently for
// good, assert each behaviour with NetBoxAtLeast instead.
func SkipNetBoxFrom(t *testing.T, major, minor int, reason string) {
	t.Helper()
	if acceptanceEnabled() && NetBoxAtLeast(t, major, minor) {
		t.Skipf("Not supported yet on NetBox %d.%d and later: %s", major, minor, reason)
	}
}

// SkipNetBoxBefore is SkipNetBoxFrom for releases before major.minor.
func SkipNetBoxBefore(t *testing.T, major, minor int, reason string) {
	t.Helper()
	if acceptanceEnabled() && !NetBoxAtLeast(t, major, minor) {
		t.Skipf("Not supported yet before NetBox %d.%d: %s", major, minor, reason)
	}
}

// acceptanceEnabled reports whether acceptance tests run at all. Without TF_ACC
// resource.Test skips them, and there may be no NetBox to ask for its version.
func acceptanceEnabled() bool {
	return os.Getenv("TF_ACC") != ""
}
