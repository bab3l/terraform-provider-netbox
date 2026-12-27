package datasources

import (
	"fmt"

	"github.com/bab3l/go-netbox"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// OwnerModel holds the owner of an object. It is part of the model of every data
// source for an object that can have one.
type OwnerModel struct {
	Owner   types.String `tfsdk:"owner"`
	OwnerID types.String `tfsdk:"owner_id"`
}

// addOwnerAttributes adds the attributes of OwnerModel to a schema.
func addOwnerAttributes(attributes map[string]schema.Attribute) {
	attributes["owner"] = nbschema.DSComputedStringAttribute("Name of the owner of the object (NetBox 4.5 and later).")
	attributes["owner_id"] = nbschema.DSComputedStringAttribute("ID of the owner of the object (NetBox 4.5 and later).")
}

func ownerFromAPI(value netbox.NullableBriefOwner) OwnerModel {
	owner := value.Get()
	if owner == nil {
		return OwnerModel{}
	}
	return OwnerModel{Owner: types.StringValue(owner.GetName()), OwnerID: types.StringValue(fmt.Sprintf("%d", owner.GetId()))}
}
