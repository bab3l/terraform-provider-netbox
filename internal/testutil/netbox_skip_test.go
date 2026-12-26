package testutil

import "testing"

func TestSkipNetBoxNeedsNoServerWithoutAcceptanceTests(t *testing.T) {
	t.Setenv("TF_ACC", "")
	t.Setenv("NETBOX_SERVER_URL", "")
	for name, skip := range map[string]func(*testing.T, int, int, string){"from": SkipNetBoxFrom, "before": SkipNetBoxBefore} {
		t.Run(name, func(t *testing.T) {
			skip(t, 4, 2, "test")
			if t.Skipped() {
				t.Error("skipped without TF_ACC")
			}
		})
	}
}
