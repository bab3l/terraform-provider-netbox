package utils

import "github.com/bab3l/go-netbox"

// ContactGroupRef is a contact group as a contact response reports it.
type ContactGroupRef struct {
	ID   int64
	Name string
	Slug string
}

// ContactGroupsFromAPI reads the groups a contact belongs to. NetBox 4.3
// replaced group with groups; older releases return at most one.
func ContactGroupsFromAPI(contact *netbox.Contact) []ContactGroupRef {
	if group := GetLegacyObject(contact.AdditionalProperties, "group"); group != nil {
		return []ContactGroupRef{{ID: group.GetId(), Name: group.GetName(), Slug: group.GetSlug()}}
	}
	groups := make([]ContactGroupRef, 0, len(contact.GetGroups()))
	for _, group := range contact.GetGroups() {
		groups = append(groups, ContactGroupRef{ID: group.GetId(), Name: group.GetName(), Slug: group.GetSlug()})
	}
	return groups
}

// ContactTitle returns a contact's title, or "" if it has none. go-netbox v0.7.0
// does not declare the field, so it is an additional property there; other
// releases declare it. ToMap has it in either case.
func ContactTitle(contact interface {
	ToMap() (map[string]interface{}, error)
}) string {
	properties, err := contact.ToMap()
	if err != nil {
		return ""
	}
	switch title := properties["title"].(type) {
	case string:
		return title
	case *string:
		if title != nil {
			return *title
		}
	}
	return ""
}
