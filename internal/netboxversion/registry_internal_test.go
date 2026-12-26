package netboxversion

import (
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/bab3l/go-netbox"
)

func TestRegistryDropsEntriesOfCollectedClients(t *testing.T) {
	key := func() weak.Pointer[netbox.APIClient] {
		client := netbox.NewAPIClient(netbox.NewConfiguration())
		Register(client, Version{4, 7})
		return weak.Make(client)
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		runtime.GC()
		if _, present := versions.Load(key); !present {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the entry outlived its client")
		}
	}
}
