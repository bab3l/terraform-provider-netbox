package utils

import (
	"encoding/json"
	"testing"

	"github.com/bab3l/go-netbox"
)

func TestGetLegacyFields(t *testing.T) {
	t.Parallel()

	var prefix netbox.Prefix
	response := `{"id": 1, "prefix": "10.0.0.0/8", "site": {"id": 3000000000, "name": "Site A", "slug": "site-a", "display": "A"},
		"nothing": null, "text": "x", "flag": false, "number": 7}`
	if err := json.Unmarshal([]byte(response), &prefix); err != nil {
		t.Fatal(err)
	}
	properties := prefix.AdditionalProperties

	site := GetLegacyObject(properties, "site")
	if site == nil {
		t.Fatal("site not found")
	}
	if site.GetId() != 3000000000 || site.GetName() != "Site A" || site.GetSlug() != "site-a" || site.GetString("display") != "A" {
		t.Errorf("site = %d %q %q %q", site.GetId(), site.GetName(), site.GetSlug(), site.GetString("display"))
	}
	if site.GetString("missing") != "" {
		t.Error("missing attribute is not empty")
	}
	for _, field := range []string{"nothing", "missing", "text"} {
		if GetLegacyObject(properties, field) != nil {
			t.Errorf("GetLegacyObject(%q) is not nil", field)
		}
	}

	if s, ok := GetLegacyString(properties, "text"); !ok || s != "x" {
		t.Errorf("text = %q, %v", s, ok)
	}
	if b, ok := GetLegacyBool(properties, "flag"); !ok || b {
		t.Errorf("flag = %v, %v", b, ok)
	}
	if n, ok := GetLegacyInt64(properties, "number"); !ok || n != 7 {
		t.Errorf("number = %d, %v", n, ok)
	}
	for _, field := range []string{"nothing", "missing"} {
		_, okString := GetLegacyString(properties, field)
		_, okBool := GetLegacyBool(properties, field)
		_, okInt := GetLegacyInt64(properties, field)
		if okString || okBool || okInt {
			t.Errorf("%q reported as present", field)
		}
	}
}

// A legacy field must reach NetBox as an ID, as null (which clears it), or not
// at all (which leaves it unchanged).
func TestSetLegacyField(t *testing.T) {
	t.Parallel()

	send := func(set func(*netbox.WritablePrefixRequest)) string {
		t.Helper()
		request := netbox.NewWritablePrefixRequest("10.0.0.0/8")
		set(request)
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}

	for want, set := range map[string]func(*netbox.WritablePrefixRequest){
		`{"prefix":"10.0.0.0/8","site":5}`:    func(r *netbox.WritablePrefixRequest) { SetLegacyField(&r.AdditionalProperties, "site", int64(5)) },
		`{"prefix":"10.0.0.0/8","site":null}`: func(r *netbox.WritablePrefixRequest) { SetLegacyField(&r.AdditionalProperties, "site", nil) },
		`{"prefix":"10.0.0.0/8"}`:             func(*netbox.WritablePrefixRequest) {},
	} {
		if got := send(set); got != want {
			t.Errorf("request = %s, want %s", got, want)
		}
	}
}
