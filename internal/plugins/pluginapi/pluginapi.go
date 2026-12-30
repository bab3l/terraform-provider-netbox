// Package pluginapi is what the packages for NetBox plugins share: finding out
// whether a plugin is installed, and requests to its API, which go-netbox doesn't
// know.
package pluginapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// Plugin is a NetBox plugin.
type Plugin struct {
	Title   string // as in its documentation
	Package string // as in PLUGINS in the NetBox configuration
	Path    string // below /api/plugins/
}

// installed holds the plugins of each server, by *netbox.APIClient.
var installed sync.Map

// Installed reports whether the server has the plugin. known is false if the
// server doesn't tell, for example because the token can't read its status.
func (p Plugin) Installed(ctx context.Context, client *netbox.APIClient) (found, known bool) {
	cached, ok := installed.Load(client)
	if !ok {
		status, httpResp, err := client.StatusAPI.StatusRetrieve(ctx).Execute()
		utils.CloseResponseBody(httpResp)
		plugins, isMap := status["plugins"].(map[string]any)
		if err != nil || !isMap {
			return false, false
		}
		cached, _ = installed.LoadOrStore(client, plugins)
	}
	plugins, _ := cached.(map[string]any)
	_, found = plugins[p.Package]
	return found, true
}

// Require adds an error for attribute if the server doesn't have the plugin.
func (p Plugin) Require(ctx context.Context, client *netbox.APIClient, attribute path.Path, diags *diag.Diagnostics) bool {
	found, known := p.Installed(ctx, client)
	if found || !known {
		return true
	}
	diags.AddAttributeError(attribute, "NetBox plugin not installed",
		fmt.Sprintf("This resource needs the NetBox plugin %s (%s), which this NetBox server doesn't have.", p.Title, p.Package))
	return false
}

// StatusError is a response with an unexpected status.
type StatusError struct {
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("NetBox answered %d %s: %s", e.Status, http.StatusText(e.Status), e.Body)
}

// Request sends a request to the API of the plugin, and decodes the response
// into result. Numbers in an any become a json.Number. Either can be nil.
func (p Plugin) Request(ctx context.Context, client *netbox.APIClient, method, path string, body, result any) error {
	cfg := client.GetConfig()
	server, err := cfg.ServerURLWithContext(ctx, "")
	if err != nil {
		return err
	}
	var content io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		content = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(server, "/")+"/api/plugins/"+p.Path+"/"+path, content)
	if err != nil {
		return err
	}
	for name, value := range cfg.DefaultHeader {
		req.Header.Set(name, value)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", cfg.UserAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer utils.CloseResponseBody(resp)
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &StatusError{Status: resp.StatusCode, Body: string(data)}
	}
	if result == nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // float64 can't hold every ID
	return decoder.Decode(result)
}
