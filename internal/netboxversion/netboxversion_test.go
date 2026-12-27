package netboxversion_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

type version = netboxversion.Version

func v(major, minor int) version { return version{Major: major, Minor: minor} }

func TestParse(t *testing.T) {
	for in, want := range map[string]version{
		"4.1.11":             v(4, 1),
		"4.5":                v(4, 5),
		"v4.1.3":             v(4, 1),
		"4.7.0-beta1":        v(4, 7),
		"4.7-beta1":          v(4, 7),
		"5.0-dev":            v(5, 0),
		"4.7.8-Docker-5.1.2": v(4, 7),
		"4.10.1":             v(4, 10),
	} {
		got, err := netboxversion.Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if got, err := netboxversion.Parse(" 4.2.9\n"); err != nil || got != v(4, 2) {
		t.Errorf("surrounding whitespace: got %v, %v", got, err)
	}
	for _, in := range []string{
		"", "4", "4.", "four.one", "Docker-5.1.2", "-4.1",
		"99999999999999999999.1", "4.99999999999999999999",
	} {
		if got, err := netboxversion.Parse(in); err == nil {
			t.Errorf("Parse(%q) = %v, want an error", in, got)
		}
	}
}

func TestVersionAtLeast(t *testing.T) {
	for _, tc := range []struct {
		v, other version
		want     bool
	}{
		{v(4, 2), v(4, 2), true},
		{v(4, 3), v(4, 2), true},
		{v(4, 1), v(4, 2), false},
		{v(4, 10), v(4, 2), true},
		{v(5, 0), v(4, 7), true},
		{v(3, 7), v(4, 1), false},
	} {
		if got := tc.v.AtLeast(tc.other); got != tc.want {
			t.Errorf("%s.AtLeast(%s) = %v, want %v", tc.v, tc.other, got, tc.want)
		}
	}
}

func TestRange(t *testing.T) {
	r := netboxversion.Range{Min: v(4, 2), Max: v(4, 7)}
	for ver, want := range map[version]bool{
		v(4, 1): false, v(4, 2): true, v(4, 5): true, v(4, 7): true, v(4, 8): false, v(4, 10): false, v(3, 5): false, v(5, 3): false,
	} {
		if got := r.Contains(ver); got != want {
			t.Errorf("%s contains %s = %v, want %v", r, ver, got, want)
		}
	}
	if got := r.String(); got != "4.2-4.7" {
		t.Errorf("String() = %q", got)
	}
	single := netboxversion.Range{Min: v(4, 1), Max: v(4, 1)}
	if got := single.String(); got != "4.1" {
		t.Errorf("String() = %q", got)
	}
	if single.Contains(v(4, 10)) {
		t.Error("4.10 is not in the 4.1 series")
	}
}

// TestCapabilityBoundaries checks each capability on the release that
// introduced it and on the one before.
func TestCapabilityBoundaries(t *testing.T) {
	for _, tc := range []struct {
		capability    netboxversion.Capability
		before, since string
	}{
		{netboxversion.Scopes, "4.1.11", "4.2.0"},
		{netboxversion.CircuitTerminationTargets, "4.1.11", "4.2.0"},
		{netboxversion.CircuitGroupMembers, "4.1.11", "4.2.0"},
		{netboxversion.MACAddressObjects, "4.1.11", "4.2.0"},
		{netboxversion.ServiceParentObject, "4.2.9", "4.3.0"},
		{netboxversion.ContactGroups, "4.2.9", "4.3.0"},
		{netboxversion.ModuleTypeProfiles, "4.2.9", "4.3.0"},
		{netboxversion.ConfigContextProfiles, "4.3.7", "4.4.0"},
		{netboxversion.ConfigContextProfileTags, "4.4.10", "4.5.0"},
		{netboxversion.DecimalCustomFieldLimits, "4.3.7", "4.4.0"},
		{netboxversion.Cooling, "4.6.10", "4.7.0"},
		{netboxversion.PortMappings, "4.4.10", "4.5.0"},
		{netboxversion.Owners, "4.4.10", "4.5.0"},
		{netboxversion.V2Tokens, "4.4.10", "4.5.0"},
		{netboxversion.RackGroups, "4.5.10", "4.6.0"},
		{netboxversion.CableBundles, "4.5.10", "4.6.0"},
		{netboxversion.VirtualMachineTypes, "4.5.10", "4.6.0"},
		{netboxversion.ModuleBayTypes, "4.6.10", "4.7.0"},
	} {
		t.Run(tc.capability.String(), func(t *testing.T) {
			if netboxversion.Supports(netboxversiontest.NewClient(t, tc.before, nil), tc.capability) {
				t.Errorf("supported on %s", tc.before)
			}
			if !netboxversion.Supports(netboxversiontest.NewClient(t, tc.since, nil), tc.capability) {
				t.Errorf("not supported on %s", tc.since)
			}
			if !strings.HasPrefix(tc.since, tc.capability.Since().String()+".") {
				t.Errorf("Since() = %s, want %s", tc.capability.Since(), tc.since)
			}
		})
	}
}

func TestUnknownVersionSupportsEverything(t *testing.T) {
	for name, client := range map[string]*netbox.APIClient{
		"unregistered client": netboxversiontest.NewClient(t, "", nil),
		"no client":           nil,
	} {
		t.Run(name, func(t *testing.T) {
			if got, known := netboxversion.Of(client); known {
				t.Fatalf("Of() = %s, want unknown", got)
			}
			var diags diag.Diagnostics
			if !netboxversion.Supports(client, netboxversion.PortMappings) ||
				!netboxversion.Require(client, netboxversion.PortMappings, path.Root("rear_ports"), &diags) {
				t.Error("an unknown version must count as supporting every capability")
			}
			if len(diags) != 0 {
				t.Errorf("diagnostics: %v", diags)
			}
		})
	}
}

func TestRequire(t *testing.T) {
	attr := path.Root("groups")

	var diags diag.Diagnostics
	if !netboxversion.Require(netboxversiontest.NewClient(t, "4.3.7", nil), netboxversion.ContactGroups, attr, &diags) || len(diags) != 0 {
		t.Fatalf("4.3: want supported without diagnostics, got %v", diags)
	}

	if netboxversion.Require(netboxversiontest.NewClient(t, "4.2.9", nil), netboxversion.ContactGroups, attr, &diags) {
		t.Fatal("4.2: want unsupported")
	}
	want := diag.NewAttributeErrorDiagnostic(attr, "Requires NetBox 4.3 or later",
		"groups needs multiple contact groups, which NetBox 4.3 introduced. The NetBox server runs 4.2.")
	if len(diags) != 1 || !diags[0].Equal(want) {
		t.Fatalf("diagnostics = %v, want %v", diags, want)
	}
}

func TestRegisterKeepsClientsApartAndReplaces(t *testing.T) {
	netboxversion.Register(nil, v(4, 1)) // must not panic, nor give nil clients a version
	if _, known := netboxversion.Of(nil); known {
		t.Error("nil client has a version")
	}

	older, newer := netboxversiontest.NewClient(t, "4.2", nil), netboxversiontest.NewClient(t, "4.7", nil)
	if got, _ := netboxversion.Of(older); got != v(4, 2) {
		t.Errorf("older = %s", got)
	}
	if got, _ := netboxversion.Of(newer); got != v(4, 7) {
		t.Errorf("newer = %s", got)
	}
	netboxversion.Register(older, v(4, 3))
	if got, _ := netboxversion.Of(older); got != v(4, 3) {
		t.Errorf("after upgrade = %s", got)
	}
}

func TestRegistryIsSafeForConcurrentUse(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			client := netbox.NewAPIClient(netbox.NewConfiguration())
			want := v(4, i)
			netboxversion.Register(client, want)
			if got, known := netboxversion.Of(client); !known || got != want {
				t.Errorf("Of() = %s, %v; want %s", got, known, want)
			}
		})
	}
	wg.Wait()
}
