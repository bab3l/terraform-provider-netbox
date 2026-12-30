// Package customobjects manages the objects of the NetBox plugin Custom Objects.
//
// Users define the types of these objects and their fields in NetBox, so
// Terraform can't know them in advance. The fields are therefore one dynamic
// attribute, and the definitions in NetBox say what its values mean.
package customobjects

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/plugins/pluginapi"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

var plugin = pluginapi.Plugin{Title: "Custom Objects", Package: "netbox_custom_objects", Path: "custom-objects"}

// Resources returns the resources for the plugin.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{NewCustomObjectResource}
}

// The kinds of fields whose values need more than a comparison.
const (
	kindArray       = "array"
	kindColor       = "color"
	kindCoordinates = "coordinates"
	kindDatetime    = "datetime"
	kindDecimal     = "decimal"
	kindInteger     = "integer"
	kindJSON        = "json"
	kindMAC         = "mac_address"
	kindMultiobject = "multiobject"
	kindMultiselect = "multiselect"
	kindObject      = "object"
	kindSelect      = "select"
	kindURL         = "url"

	// These are not in NetBox: half of a coordinates field, and the title of a URL.
	kindCoordinate = "coordinate"
	kindTitle      = "title"
)

// field is the definition of a field.
type field struct {
	Name        string `json:"name"`
	Kind        string `json:"type"`
	Element     string `json:"array_element_type"`
	Polymorphic bool   `json:"is_polymorphic"`
}

// objectType is the definition of a type of custom objects.
type objectType struct {
	ID     int64   `json:"id"`
	Slug   string  `json:"slug"`
	Table  string  `json:"table_model_name"`
	Fields []field `json:"fields"`
}

// fields returns the fields by the names that objects of the type have them
// under: two for coordinates and URLs.
func (t *objectType) fields() map[string]field {
	fields := make(map[string]field, len(t.Fields))
	for _, f := range t.Fields {
		switch f.Kind {
		case kindCoordinates:
			for _, half := range []string{"_latitude", "_longitude"} {
				fields[f.Name+half] = field{Name: f.Name + half, Kind: kindCoordinate}
			}
			continue
		case kindURL:
			fields[f.Name+"_title"] = field{Name: f.Name + "_title", Kind: kindTitle}
		}
		fields[f.Name] = f
	}
	return fields
}

// findType returns the type with the slug, or nil if there is none.
func findType(ctx context.Context, client *netbox.APIClient, slug string) (*objectType, error) {
	var list struct {
		Results []objectType `json:"results"`
	}
	if err := plugin.Request(ctx, client, http.MethodGet, "custom-object-types/?slug="+url.QueryEscape(slug), nil, &list); err != nil {
		return nil, fmt.Errorf("could not read custom object type %q: %w", slug, err)
	}
	for i := range list.Results {
		if list.Results[i].Slug == slug {
			return &list.Results[i], nil
		}
	}
	return nil, nil
}

// References to custom objects contain the type of the object. Configurations
// have it as custom-objects.<slug>, as the plugin does in the fields of a type.
// Objects have the name of a table instead.
const (
	configuredApp = "custom-objects"
	tableApp      = "netbox_custom_objects"
)

// referenceTypes translates the types in references, and remembers them.
type referenceTypes struct {
	ctx    context.Context
	client *netbox.APIClient
	known  map[string]string
}

func newReferenceTypes(ctx context.Context, client *netbox.APIClient) *referenceTypes {
	return &referenceTypes{ctx: ctx, client: client, known: map[string]string{}}
}

// toTable translates what a configuration has.
func (r *referenceTypes) toTable(name string) (string, error) {
	app, slug, _ := strings.Cut(name, ".")
	if app != configuredApp {
		return strings.ToLower(name), nil
	}
	return r.lookup(name, func() (string, error) {
		found, err := findType(r.ctx, r.client, slug)
		if err != nil {
			return "", err
		}
		if found == nil {
			return "", fmt.Errorf("NetBox has no custom object type with the slug %q", slug)
		}
		return tableApp + "." + strings.ToLower(found.Table), nil
	})
}

// fromTable translates what NetBox returns.
func (r *referenceTypes) fromTable(name string) (string, error) {
	app, table, _ := strings.Cut(name, ".")
	id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(table, "table"), "model"), 10, 64)
	if isTable := app == tableApp && err == nil; !isTable {
		return name, nil
	}
	return r.lookup(name, func() (string, error) {
		var found objectType
		if err := plugin.Request(r.ctx, r.client, http.MethodGet, fmt.Sprintf("custom-object-types/%d/", id), nil, &found); err != nil {
			return "", fmt.Errorf("could not read custom object type ID %d: %w", id, err)
		}
		return configuredApp + "." + found.Slug, nil
	})
}

func (r *referenceTypes) lookup(key string, find func() (string, error)) (string, error) {
	if found, ok := r.known[key]; ok {
		return found, nil
	}
	found, err := find()
	if err == nil {
		r.known[key] = found
	}
	return found, err
}
