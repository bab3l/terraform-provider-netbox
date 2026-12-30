package customobjects

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// The lookups that a filter of the plugin can have after two underscores.
var (
	numberLookups = []string{"empty", "gt", "gte", "lt", "lte", "n"}
	longLookups   = []string{"ic", "ie", "iew", "iregex", "isw", "n", "nic", "nie", "niew", "nisw", "regex"}
	textLookups   = append([]string{"empty"}, longLookups...)
	tagLookups    = []string{"any", "n"}
)

// filterNames returns the filters for the objects of a type, with their lookups.
// NetBox ignores any other filter and returns every object, so that the provider
// has to refuse it.
func (t *objectType) filterNames() map[string][]string {
	names := map[string][]string{
		"id": numberLookups, "created": numberLookups, "last_updated": numberLookups,
		"tag": tagLookups, "tag_id": tagLookups, "owner_id": {"n"}, "owner_group_id": nil, "q": nil,
		"created_by_request": nil, "modified_by_request": nil, "updated_by_request": nil,
	}
	for _, f := range t.Fields {
		if scalar(choice(f.FilterLogic)) == "disabled" {
			continue
		}
		switch f.Kind {
		case kindCoordinates:
			for name := range t.columns(f) {
				names[name] = numberLookups
			}
		case kindInteger, kindDecimal, kindDate, kindDatetime:
			names[f.Name] = numberLookups
		case kindColor, kindSelect, kindText, kindURL:
			names[f.Name] = textLookups
		case kindLongtext, kindMAC, kindMultiselect:
			names[f.Name] = longLookups
		case kindJSON:
			names[f.Name] = []string{"empty", "n"}
		case kindArray:
			names[f.Name] = []string{"len"}
		case kindObject, kindMultiobject:
			for _, related := range f.Related {
				names[f.Name+"_"+related.App+"_"+related.Model] = nil
			}
			if !f.Polymorphic {
				names[f.Name] = nil
				if f.Kind == kindObject {
					names[f.Name+"_id"] = nil
				}
			}
		default: // boolean
			names[f.Name] = nil
		}
	}
	return names
}

// checkFilter returns an error for a filter that NetBox would ignore.
func (t *objectType) checkFilter(filter string) error {
	names := t.filterNames()
	name, lookup, hasLookup := strings.Cut(filter, "__")
	lookups, exists := names[name]
	switch {
	case !exists:
		return fmt.Errorf("the custom object type %s has no filter %s. Its filters are: %s", t.Slug, name, strings.Join(slices.Sorted(maps.Keys(names)), ", "))
	case hasLookup && len(lookups) == 0:
		return fmt.Errorf("the filter %s has no lookups, such as __%s", name, lookup)
	case hasLookup && !slices.Contains(lookups, lookup):
		return fmt.Errorf("the filter %s has no lookup __%s. Its lookups are: __%s", name, lookup, strings.Join(lookups, ", __"))
	}
	return nil
}
