// Package netboxversion is the one place that knows which NetBox release the
// provider is talking to and what that release can do.
//
// The provider reads the version once, when it is configured, and records it
// for its API client with Register. Resources and data sources receive only
// that client, and ask about it by capability, not by version number:
//
//	if netboxversion.Supports(r.client, netboxversion.ContactGroups) {
//		// send groups
//	} else {
//		// send group
//	}
//
// or, for an attribute that has no equivalent on older releases:
//
//	if !netboxversion.Require(r.client, netboxversion.ContactGroups, path.Root("groups"), &resp.Diagnostics) {
//		return
//	}
//
// # Unknown versions
//
// When the version is unknown, every capability is reported as supported, so
// the provider talks to NetBox as it would to the newest release. That is the
// case when /api/status/ failed or reported something unparsable, and when
// there is no client yet (terraform validate). It is the safe choice because
// the provider never refuses an attribute the server may well support, and
// never sends fields that newer releases have removed, which NetBox ignores
// without an error. An older server that gets a request it does not understand
// still answers with its own error or a visible difference.
package netboxversion

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Supported is the range of NetBox releases the provider is tested with. The
// provider warns when it connects to a server outside it. The releases CI tests
// are in tools/acceptance/netbox-versions.json; a unit test there compares the two.
var Supported = Range{Min: Version{4, 2}, Max: Version{4, 7}}

// Version is a NetBox feature release such as 4.7. Patch releases do not
// change the API, so they are not kept.
type Version struct {
	Major, Minor int
}

// versionPattern accepts what /api/status/ reports as netbox-version: "4.1.11",
// "4.7.0-beta1" and, from the netbox-docker images, "4.7.8-Docker-5.1.2".
var versionPattern = regexp.MustCompile(`^v?(\d+)\.(\d+)(\D.*)?$`)

// Parse reads the major and minor number from a NetBox version string. A
// pre-release counts as the release it precedes.
func Parse(s string) (Version, error) {
	m := versionPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}, fmt.Errorf("unrecognised NetBox version %q", s)
	}
	major, err := strconv.Atoi(m[1])
	if err != nil {
		return Version{}, fmt.Errorf("unrecognised NetBox version %q: %w", s, err)
	}
	minor, err := strconv.Atoi(m[2])
	if err != nil {
		return Version{}, fmt.Errorf("unrecognised NetBox version %q: %w", s, err)
	}
	return Version{Major: major, Minor: minor}, nil
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d", v.Major, v.Minor)
}

// AtLeast reports whether v is the same release as other or a later one.
func (v Version) AtLeast(other Version) bool {
	if v.Major != other.Major {
		return v.Major > other.Major
	}
	return v.Minor >= other.Minor
}

// Range is an inclusive range of NetBox releases.
type Range struct {
	Min, Max Version
}

// Contains reports whether v lies in the range.
func (r Range) Contains(v Version) bool {
	return v.AtLeast(r.Min) && r.Max.AtLeast(v)
}

func (r Range) String() string {
	if r.Min == r.Max {
		return r.Min.String()
	}
	return r.Min.String() + "-" + r.Max.String()
}
