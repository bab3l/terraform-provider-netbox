package customobjects

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bab3l/go-netbox"
)

// Types are read once until one changes, and nothing else runs during a change.
func TestDefinitions(t *testing.T) {
	t.Parallel()
	var reads, changes, running atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		now := running.Add(1)
		defer running.Add(-1)
		time.Sleep(time.Millisecond)
		if r.Method != http.MethodGet {
			changes.Add(1)
			if now > 1 || running.Load() > 1 {
				t.Error("a type changes during another request")
			}
			_, _ = io.WriteString(w, `{}`)
			return
		}
		reads.Add(1)
		_, _ = fmt.Fprintf(w, `{"results": [{"id": 1, "slug": "a", "fields": [{"name": "f%d", "type": "text"}]}]}`, changes.Load())
	}))
	t.Cleanup(server.Close)
	configuration := netbox.NewConfiguration()
	configuration.Servers = netbox.ServerConfigurations{{URL: server.URL}}
	client, ctx := netbox.NewAPIClient(configuration), context.Background()

	for range 3 {
		if found, err := findType(ctx, client, "a"); err != nil || found == nil {
			t.Fatal(found, err)
		}
	}
	if got := reads.Load(); got != 1 {
		t.Errorf("read the type %d times, want 1", got)
	}

	var wait sync.WaitGroup
	for range 10 {
		wait.Go(func() {
			if err := changeDefinition(ctx, client, http.MethodPost, fieldsPath, map[string]any{}, nil); err != nil {
				t.Error(err)
			}
			if _, err := findType(ctx, client, "a"); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	found, err := findType(ctx, client, "a")
	if err != nil || found.Fields[0].Name != "f10" {
		t.Errorf("the type is %+v (%v), want the field f10", found, err)
	}
}

func TestCheckFilter(t *testing.T) {
	t.Parallel()
	site := []contentType{{App: "dcim", Model: "site"}, {App: "dcim", Model: "rack"}}
	objectType := &objectType{Slug: "a", Fields: []field{
		{Name: "name", Kind: kindText}, {Name: "off", Kind: kindText, FilterLogic: "disabled"}, {Name: "cores", Kind: kindInteger}, {Name: "active", Kind: kindBoolean},
		{Name: "place", Kind: kindCoordinates}, {Name: "docs", Kind: kindURL}, {Name: "data", Kind: kindJSON}, {Name: "list", Kind: kindArray},
		{Name: "site", Kind: kindObject}, {Name: "sites", Kind: kindMultiobject}, {Name: "any", Kind: kindObject, Polymorphic: true, Related: site},
	}}
	for filter, valid := range map[string]bool{
		"name": true, "name__isw": true, "name__gt": false, "names": false, "off": false, "cores__gte": true, "cores__isw": false,
		"active": true, "active__n": false, "place": false, "place_latitude__lt": true, "docs": true, "docs_title": false, "data__empty": true, "data__ic": false,
		"list__len": true, "list__n": false, "site": true, "site_id": true, "sites": true, "sites_id": false, "any": false, "any_dcim_rack": true, "any_dcim_device": false,
		"id": true, "id__gt": true, "q": true, "tag": true, "tag__n": true, "owner_id": true, "owner": false, "limit": false, "": false, "name__": false,
	} {
		if err := objectType.checkFilter(filter); (err == nil) != valid {
			t.Errorf("filter %q: %v, want valid = %v", filter, err, valid)
		}
	}
}

func TestSamePredicates(t *testing.T) {
	t.Parallel()
	const field = `{"id": 7, "url": "http://localhost/", "name": "a", "schema_id": 1}`
	for name, tt := range map[string]struct {
		configured, netbox string
		want               bool
	}{
		"none":         {`null`, `[]`, true},
		"number":       {`[{"field": "7", "lookup": "gt", "value": 2.0}]`, `[{"field": ` + field + `, "lookup": "gt", "value": 2}]`, true},
		"other lookup": {`[{"field": 7, "lookup": "gte", "value": 2}]`, `[{"field": ` + field + `, "lookup": "gt", "value": 2}]`, false},
		"other field":  {`[{"field": 8, "lookup": "gt", "value": 2}]`, `[{"field": ` + field + `, "lookup": "gt", "value": 2}]`, false},
		"comparison":   {`[{"field": 7, "lookup": "gt", "value": {"field": "7"}}]`, `[{"field": ` + field + `, "lookup": "gt", "value": {"field": ` + field + `}}]`, true},
		"list":         {`[{"field": 7, "lookup": "in", "value": [1, 2]}]`, `[{"field": ` + field + `, "lookup": "in", "value": [1, 2]}]`, true},
		"time zone":    {`[{"field": 7, "lookup": "gt", "value": "2026-01-02T03:04:05+08:00"}]`, `[{"field": ` + field + `, "lookup": "gt", "value": "2026-01-01T19:04:05Z"}]`, true},
		"invalid":      {`[{"field": 7, "value": 1}]`, `[]`, false},
		"not a list":   {`{"field": 7}`, `[]`, false},
	} {
		if got := samePredicates(decode(t, tt.configured), decode(t, tt.netbox)); got != tt.want {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
}

func TestOutdatedWorker(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]bool{
		`{"error": "relation \"custom_objects_54\" does not exist\nLINE 1: ...", "exception": "ProgrammingError"}`: true,
		`{"error": "column custom_objects_49.a does not exist\nLINE 1: ...", "exception": "ProgrammingError"}`:     true,
		`{"error": "column custom_objects_49.c_id does not exist"}`:                                                true,
		`{"error": "relation \"dcim_site\" does not exist"}`:                                                       false,
		`{"error": "duplicate key value violates unique constraint \"custom_objects_54_a\""}`:                      false,
	} {
		if got := OutdatedWorker(body); got != want {
			t.Errorf("%s: got %v, want %v", body, got, want)
		}
	}
}

// As measured with NetBox 4.7.8 and version 1.0.1 of the plugin.
func TestConverts(t *testing.T) {
	t.Parallel()
	for change, want := range map[[2]string]bool{
		{kindText, kindInteger}: true, {kindText, kindMAC}: false, {kindLongtext, kindMAC}: true, {kindSelect, kindMultiselect}: true, {kindMAC, kindText}: true,
		{kindInteger, kindDecimal}: true, {kindInteger, kindBoolean}: false, {kindBoolean, kindInteger}: false, {kindDate, kindDatetime}: true, {kindDate, kindInteger}: false,
		{kindJSON, kindBoolean}: true, {kindJSON, kindDate}: false, {kindInteger, kindJSON}: false, {kindMultiselect, kindSelect}: true, {kindMultiselect, kindJSON}: false,
		{kindText, kindURL}: false, {kindURL, kindText}: false, {kindObject, kindText}: false, {kindText, kindArray}: false, {kindCoordinates, kindText}: false,
	} {
		if got := converts(change[0], change[1]); got != want {
			t.Errorf("%s to %s: got %v, want %v", change[0], change[1], got, want)
		}
	}
}

// A server can return fewer objects per page than the provider asks for.
func TestEachObject(t *testing.T) {
	t.Parallel()
	const count, pageSize = 7, 3
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("ordering") != "id" || r.URL.Query().Get("cores__gt") != "1" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		page := map[string]any{"results": []any{}, "next": nil}
		for id := offset + 1; id <= min(offset+pageSize, count); id++ {
			page["results"] = append(page["results"].([]any), map[string]any{"id": id})
		}
		if offset+pageSize < count {
			page["next"] = "http://localhost/next"
		}
		_ = json.NewEncoder(w).Encode(page)
	}))
	t.Cleanup(server.Close)
	configuration := netbox.NewConfiguration()
	configuration.Servers = netbox.ServerConfigurations{{URL: server.URL}}
	client := netbox.NewAPIClient(configuration)

	for stopAt, want := range map[string]string{"": "1234567", "4": "1234"} {
		got := ""
		err := eachObject(context.Background(), client, "a", url.Values{"cores__gt": {"1"}}, func(object map[string]any) bool {
			got += scalar(object["id"])
			return scalar(object["id"]) != stopAt
		})
		if err != nil || got != want {
			t.Errorf("visited %s (%v), want %s", got, err, want)
		}
	}
}
