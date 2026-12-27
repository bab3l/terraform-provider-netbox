package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bab3l/go-netbox"
)

func TestDecodeTagSlugs(t *testing.T) {
	t.Parallel()
	const slugs = `{"id": 7, "name": "p", "schema": {"tags": ["kept"]}, "tags": ["a", "b"]}`
	for name, tt := range map[string]struct {
		status int
		body   string
		want   []string // nil means an error
	}{
		"slugs":   {http.StatusOK, slugs, []string{"a", "b"}},
		"objects": {http.StatusOK, `{"id": 7, "name": "p", "tags": [{"id": 1, "name": "A", "slug": "a"}]}`, []string{"a"}},
		"no tags": {http.StatusOK, `{"id": 7, "name": "p", "tags": []}`, []string{}},
		"error":   {http.StatusBadRequest, slugs, nil},
		"invalid": {http.StatusOK, `{"id": "x", "tags": ["a"]}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := tt.body
				if r.URL.Path == "/api/extras/config-context-profiles/" {
					body = `{"count": 1, "results": [` + body + `]}`
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(body))
			}))
			t.Cleanup(server.Close)
			config := netbox.NewConfiguration()
			config.Servers = netbox.ServerConfigurations{{URL: server.URL}}
			client := netbox.NewAPIClient(config).ExtrasAPI

			check := func(profile *netbox.ConfigContextProfile, err error) {
				t.Helper()
				if tt.want == nil {
					if err == nil {
						t.Error("no error")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if profile.GetId() != 7 || len(profile.GetTags()) != len(tt.want) {
					t.Fatalf("got ID %d and tags %v", profile.GetId(), profile.GetTags())
				}
				for i, tag := range profile.GetTags() {
					if tag.GetSlug() != tt.want[i] {
						t.Errorf("tag %d = %q, want %q", i, tag.GetSlug(), tt.want[i])
					}
				}
			}
			profile, _, err := DecodeTagSlugs(client.ExtrasConfigContextProfilesRetrieve(t.Context(), 7).Execute())
			check(profile, err)
			list, _, err := DecodeTagSlugs(client.ExtrasConfigContextProfilesList(t.Context()).Execute())
			if err != nil {
				check(nil, err)
			} else {
				check(&list.Results[0], nil)
			}
		})
	}
}
