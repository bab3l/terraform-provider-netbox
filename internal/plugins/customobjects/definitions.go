// Package customobjects manages the objects of the NetBox plugin Custom Objects.
//
// Users define the types of these objects and their fields in NetBox, so
// Terraform can't know them in advance. The fields are therefore one dynamic
// attribute, and the definitions in NetBox say what its values mean.
package customobjects

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/plugins/pluginapi"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

var plugin = pluginapi.Plugin{Title: "Custom Objects", Package: "netbox_custom_objects", Path: "custom-objects", Oldest: "1.0.0"}

// Resources returns the resources for the plugin.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{
		NewCustomObjectResource,
		NewCustomObjectTypeResource,
		NewCustomObjectTypeFieldResource,
		NewCustomObjectTypeConstraintResource,
	}
}

// DataSources returns the data sources for the plugin.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewCustomObjectDataSource,
		NewCustomObjectsDataSource,
		NewCustomObjectLinksDataSource,
		NewCustomObjectTypeDataSource,
		NewCustomObjectTypeFieldDataSource,
		NewCustomObjectTypeConstraintDataSource,
	}
}

// Paths below the API of the plugin.
const (
	typesPath       = "custom-object-types/"
	fieldsPath      = "custom-object-type-fields/"
	constraintsPath = "custom-object-type-constraints/"
)

// The kinds of fields whose values need more than a comparison.
const (
	kindArray       = "array"
	kindColor       = "color"
	kindCoordinates = "coordinates"
	kindDatetime    = "datetime"
	kindDate        = "date"
	kindText        = "text"
	kindLongtext    = "longtext"
	kindBoolean     = "boolean"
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
	ID          int64         `json:"id"`
	Name        string        `json:"name"`
	Kind        string        `json:"type"`
	Element     string        `json:"array_element_type"`
	Polymorphic bool          `json:"is_polymorphic"`
	Label       string        `json:"label"`
	Description string        `json:"description"`
	Required    bool          `json:"required"`
	Unique      bool          `json:"unique"`
	Primary     bool          `json:"primary"`
	Default     any           `json:"default"`
	FilterLogic any           `json:"filter_logic"`
	Related     []contentType `json:"related_object_types"`
}

// objectType is the definition of a type of custom objects.
type objectType struct {
	ID            int64   `json:"id"`
	Slug          string  `json:"slug"`
	Table         string  `json:"table_model_name"`
	ConfigContext bool    `json:"config_context_enabled"`
	Fields        []field `json:"fields"`
}

func (t *objectType) idText() string { return strconv.FormatInt(t.ID, 10) }

// fields returns the fields by the names that objects of the type have them
// under.
func (t *objectType) fields() map[string]field {
	fields := make(map[string]field, len(t.Fields))
	for _, f := range t.Fields {
		maps.Copy(fields, t.columns(f))
	}
	return fields
}

// columns returns what objects have for one field: two values for coordinates
// and URLs.
func (*objectType) columns(f field) map[string]field {
	switch f.Kind {
	case kindCoordinates:
		return map[string]field{
			f.Name + "_latitude":  {Name: f.Name + "_latitude", Kind: kindCoordinate},
			f.Name + "_longitude": {Name: f.Name + "_longitude", Kind: kindCoordinate},
		}
	case kindURL:
		return map[string]field{f.Name: f, f.Name + "_title": {Name: f.Name + "_title", Kind: kindTitle}}
	}
	return map[string]field{f.Name: f}
}

// definitionLock keeps requests from running while a type, field or constraint
// changes. Terraform sends several at once, and the plugin answers some with an
// error 500 if a table changes meanwhile, or if two types are created.
var definitionLock sync.RWMutex

// changeDefinition sends a request that changes a type, field or constraint.
func changeDefinition(ctx context.Context, client *netbox.APIClient, method, address string, body, result any) error {
	// This must not hold the lock: whoever reads a type waits for it.
	defer forgetTypes(client)
	definitionLock.Lock()
	defer definitionLock.Unlock()
	return plugin.Request(ctx, client, method, address, body, result)
}

// droppedTable matches the error that PostgreSQL gives for the table of a type.
var droppedTable = regexp.MustCompile(`(relation|column) \\?"?custom_objects_\d+\S* does not exist`)

// OutdatedWorker reports whether an error 500 comes from a worker process of
// NetBox that still has a type or field which another one deleted. NetBox looks for
// custom objects when it deletes a tag, an owner or another object that they can
// refer to, so these keep failing on that worker in version 1.0 of the plugin.
func OutdatedWorker(body string) bool { return droppedTable.MatchString(body) }

// request sends any other request.
func request(ctx context.Context, client *netbox.APIClient, method, address string, body, result any) error {
	definitionLock.RLock()
	defer definitionLock.RUnlock()
	return plugin.Request(ctx, client, method, address, body, result)
}

// definitions holds the types that were read, so that every object doesn't read
// its type again. Terraform starts the provider for each run, so they don't get
// old. Whoever changes a type calls forget.
type definitions struct {
	mu    sync.Mutex
	types []*objectType
}

// known holds the definitions of each server, by *netbox.APIClient.
var known sync.Map

func definitionsOf(client *netbox.APIClient) *definitions {
	found, _ := known.LoadOrStore(client, &definitions{})
	return found.(*definitions) //nolint:forcetypeassert // nothing else is stored
}

func forgetTypes(client *netbox.APIClient) {
	d := definitionsOf(client)
	d.mu.Lock()
	defer d.mu.Unlock()
	d.types = nil
}

func (d *definitions) find(is func(*objectType) bool, read func() (*objectType, error)) (*objectType, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i := slices.IndexFunc(d.types, is); i >= 0 {
		return d.types[i], nil
	}
	found, err := read()
	if err == nil && found != nil {
		d.types = append(d.types, found)
	}
	return found, err
}

// findType returns the type with the ID or slug, or nil if there is none.
func findType(ctx context.Context, client *netbox.APIClient, name string) (*objectType, error) {
	if id, ok := utils.ParseReferenceID(name); ok {
		return typeByID(ctx, client, id)
	}
	return typeBySlug(ctx, client, name)
}

func typeBySlug(ctx context.Context, client *netbox.APIClient, slug string) (*objectType, error) {
	is := func(t *objectType) bool { return t.Slug == slug }
	return definitionsOf(client).find(is, func() (*objectType, error) {
		var list struct {
			Results []*objectType `json:"results"`
		}
		err := request(ctx, client, http.MethodGet, typesPath+"?slug="+url.QueryEscape(slug), nil, &list)
		if isNotFound(err) {
			return nil, nil // The plugin is gone, which the callers check.
		}
		if err != nil {
			return nil, fmt.Errorf("could not read custom object type %q: %w", slug, err)
		}
		if i := slices.IndexFunc(list.Results, is); i >= 0 {
			return list.Results[i], nil
		}
		return nil, nil
	})
}

// typeByID returns the type with the ID, or nil if there is none.
func typeByID(ctx context.Context, client *netbox.APIClient, id int64) (*objectType, error) {
	return definitionsOf(client).find(func(t *objectType) bool { return t.ID == id }, func() (*objectType, error) {
		found := &objectType{}
		err := request(ctx, client, http.MethodGet, fmt.Sprintf("%s%d/", typesPath, id), nil, found)
		if isNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("could not read custom object type ID %d: %w", id, err)
		}
		return found, nil
	})
}

func isNotFound(err error) bool {
	var status *pluginapi.StatusError
	return errors.As(err, &status) && status.Status == http.StatusNotFound
}

// References to custom objects contain the type of the object. Configurations can
// have it as custom-objects.<slug>, as the plugin accepts for the fields of a type.
// NetBox itself has the name of a table instead, which a new slug doesn't change.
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
		found, err := typeBySlug(r.ctx, r.client, slug)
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
		found, err := typeByID(r.ctx, r.client, id)
		if err != nil {
			return "", err
		}
		if found == nil {
			return name, nil // The token can't read it.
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

// eachObject calls visit with every object of a type that matches the query,
// until it returns false.
func eachObject(ctx context.Context, client *netbox.APIClient, slug string, query url.Values, visit func(map[string]any) bool) error {
	return eachBelow(ctx, client, objectPath(slug, ""), query, visit)
}

// eachBelow does the same for anything that a path lists.
func eachBelow(ctx context.Context, client *netbox.APIClient, address string, query url.Values, visit func(map[string]any) bool) error {
	const pageSize = 250
	query = maps.Clone(query)
	if query == nil {
		query = url.Values{}
	}
	query.Set("ordering", "id") // Pages need a fixed order.
	query.Set("limit", strconv.Itoa(pageSize))
	for offset := 0; ; {
		query.Set("offset", strconv.Itoa(offset))
		var page struct {
			Next    *string          `json:"next"`
			Results []map[string]any `json:"results"`
		}
		if err := request(ctx, client, http.MethodGet, address+"?"+query.Encode(), nil, &page); err != nil {
			return err
		}
		for _, object := range page.Results {
			if !visit(object) {
				return nil
			}
		}
		if page.Next == nil || len(page.Results) == 0 {
			return nil
		}
		offset += len(page.Results) // A server can have a smaller limit.
	}
}
