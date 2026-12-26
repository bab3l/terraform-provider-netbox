// Package testutil provides utilities for acceptance testing of the Netbox provider.

package testutil

import (
	"context"
	"net/http"
	"os"
	"slices"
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

// registerNewObjectsCleanup deletes the objects that list returns after the
// test but did not return before it. Use it for objects found by a key that
// several objects can share, such as a VLAN's VID: the ones that existed before
// the test belong to someone else. Register it before the test creates anything.
func (c *CleanupResource) registerNewObjectsCleanup(what string, list func(context.Context) ([]int64, error), destroy func(context.Context, int64) error) {
	c.t.Helper()

	listCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	existing, err := list(listCtx)
	if err != nil {
		c.t.Logf("Cleanup: skipped for %s, failed to list what exists: %v", what, err)
		return
	}

	c.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ids, err := list(ctx)
		if err != nil {
			c.t.Logf("Cleanup: failed to list %s: %v", what, err)
			return
		}
		for _, id := range ids {
			if slices.Contains(existing, id) {
				continue
			}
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
