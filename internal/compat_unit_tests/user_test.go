package compat_unit_tests

import (
	"context"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// NetBox 4.5 removed is_staff from users.
func TestUserIsStaff(t *testing.T) {
	const user = `{"id": 1, "url": "", "display": "admin", "username": "admin", "is_active": true`
	tests := map[string]struct {
		body string
		want types.Bool
	}{
		"4.4 staff":     {user + `, "is_staff": true}`, types.BoolValue(true)},
		"4.4 not staff": {user + `, "is_staff": false}`, types.BoolValue(false)},
		"4.5":           {user + `}`, types.BoolNull()},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			state := readDataSource(t, datasources.NewUserDataSource(), object(t, []byte(tt.body)))
			var got types.Bool
			if diags := state.GetAttribute(context.Background(), path.Root("is_staff"), &got); diags.HasError() {
				t.Fatal(diags)
			}
			if !got.Equal(tt.want) {
				t.Errorf("is_staff = %s, want %s", got, tt.want)
			}
		})
	}
}
