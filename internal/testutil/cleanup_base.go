// Package testutil provides utilities for acceptance testing of the Netbox provider.

package testutil

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/bab3l/go-netbox"
)

// CleanupResource is a helper to register cleanup functions that will run

// even if the test fails. Use this with t.Cleanup() to ensure resources

// are deleted via the API as a fallback.

type CleanupResource struct {
	client *netbox.APIClient

	t *testing.T
}

// NewCleanupResource creates a new cleanup helper.

func NewCleanupResource(t *testing.T) *CleanupResource {

	t.Helper()

	if os.Getenv("TF_ACC") == "" {

		t.Skip("TF_ACC must be set for acceptance tests")

	}

	client, err := GetSharedClient()

	if err != nil {

		t.Fatalf("Failed to get shared client for cleanup: %v", err)

	}

	return &CleanupResource{

		client: client,

		t: t,
	}

}

// registerCleanup deletes the objects that list returns after the test. list
// must find them by something only this test uses, such as a random name: other
// tests run at the same time on the same NetBox, in this and in other packages.
//
// That is why prefixes, IP addresses, IP ranges and FHRP groups have no cleanup
// function. They have only values that two tests can draw, so a cleanup could
// delete another test's object. Terraform's own destroy removes them.
func (c *CleanupResource) registerCleanup(what string, list func(context.Context) ([]int64, error), destroy func(context.Context, int64) error) {
	c.t.Helper()
	c.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ids, err := list(ctx)
		if err != nil {
			c.t.Logf("Cleanup: failed to list %s: %v", what, err)
			return
		}
		for _, id := range ids {
			if err := destroy(ctx, id); err != nil {
				c.t.Logf("Cleanup: failed to delete %s (ID %d): %v", what, id, err)
			} else {
				c.t.Logf("Cleanup: successfully deleted %s (ID %d)", what, id)
			}
		}
	})
}

// objectIDs returns the IDs of a list call's results, or its error.
func objectIDs[T any, PT interface {
	*T
	GetId() int64
}](objects []T, err error) ([]int64, error) {
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(objects))
	for i := range objects {
		ids[i] = PT(&objects[i]).GetId()
	}
	return ids, nil
}

func closeBody(resp *http.Response) {
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
}
