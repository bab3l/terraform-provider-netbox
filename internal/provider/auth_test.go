package provider

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflogtest"
)

const (
	testV1Token = "0123456789abcdef0123456789abcdef01234567"                  //nolint:gosec // documented development token
	testV2Token = "nbt_exampleKey12.exampleSecretexampleSecretexampleSecret1" //nolint:gosec // made up
)

// configure runs the provider's Configure against serverURL and returns its
// response and everything it logged.
func configure(t *testing.T, serverURL, token string) (*provider.ConfigureResponse, string) {
	t.Helper()
	t.Setenv("NETBOX_MAX_RETRIES", "0")
	var logs bytes.Buffer
	ctx := tflogtest.RootLogger(context.Background(), &logs)

	p := New("test")()
	var schemaResp provider.SchemaResponse
	p.Schema(ctx, provider.SchemaRequest{}, &schemaResp)
	objectType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, attrType := range objectType.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	values["server_url"] = tftypes.NewValue(tftypes.String, serverURL)
	values["api_token"] = tftypes.NewValue(tftypes.String, token)

	var resp provider.ConfigureResponse
	p.Configure(ctx, provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objectType, values)},
	}, &resp)
	return &resp, logs.String()
}

// assertNoToken fails when text contains the token or, for a v2 token, its
// secret part.
func assertNoToken(t *testing.T, where, text, token string) {
	t.Helper()
	secret := token[strings.Index(token, ".")+1:]
	if strings.Contains(text, secret) {
		t.Errorf("%s contain the API token: %s", where, text)
	}
}

func diagnosticsText(resp *provider.ConfigureResponse) string {
	var sb strings.Builder
	for _, d := range resp.Diagnostics {
		sb.WriteString(d.Summary() + "\n" + d.Detail() + "\n")
	}
	return sb.String()
}

func TestConfigureSendsTokenWithMatchingSchemeAndNeverPrintsIt(t *testing.T) {
	for name, tc := range map[string]struct{ token, want string }{
		"v1": {testV1Token, "Token " + testV1Token},
		"v2": {testV2Token, "Bearer " + testV2Token},
	} {
		for status, code := range map[string]int{"accepted": http.StatusOK, "rejected": http.StatusForbidden} {
			t.Run(name+" "+status, func(t *testing.T) {
				var got string
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					got = r.Header.Get("Authorization")
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(code)
					_, _ = w.Write([]byte(`{"netbox-version": "4.7.8"}`))
				}))
				defer srv.Close()

				resp, logs := configure(t, srv.URL, tc.token)
				if resp.Diagnostics.HasError() {
					t.Fatalf("diagnostics: %v", resp.Diagnostics)
				}
				if got != tc.want {
					t.Errorf("Authorization = %q, want %q", got, tc.want)
				}
				if !strings.Contains(logs, "Configured Netbox client") {
					t.Fatal("no provider logs captured")
				}
				assertNoToken(t, "logs", logs, tc.token)
				assertNoToken(t, "diagnostics", diagnosticsText(resp), tc.token)
			})
		}
	}
}

// TestConfigureDoesNotPrintMalformedToken covers a token net/http refuses to
// send, such as one read from a file with its line break.
func TestConfigureDoesNotPrintMalformedToken(t *testing.T) {
	for _, token := range []string{testV1Token, testV2Token} {
		resp, logs := configure(t, "http://127.0.0.1:1", token+"\n")
		if !strings.Contains(logs, "Could not read the NetBox version") {
			t.Fatalf("expected the status request to fail: %s", logs)
		}
		assertNoToken(t, "logs", logs, token)
		assertNoToken(t, "diagnostics", diagnosticsText(resp), token)
	}
}

func TestConfigureRejectsV2TokenBeforeNetBox45(t *testing.T) {
	version := "4.4.10"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"netbox-version": "` + version + `"}`))
	}))
	defer srv.Close()

	resp, _ := configure(t, srv.URL, testV2Token)
	errs := resp.Diagnostics.Errors()
	if len(errs) != 1 || errs[0].Summary() != "Requires NetBox 4.5 or later" {
		t.Fatalf("errors = %v, want one \"Requires NetBox 4.5 or later\"", errs)
	}
	if withPath, ok := errs[0].(interface{ Path() path.Path }); !ok || !withPath.Path().Equal(path.Root("api_token")) {
		t.Errorf("the error should point at api_token: %v", errs[0])
	}
	assertNoToken(t, "diagnostics", diagnosticsText(resp), testV2Token)

	if resp, _ := configure(t, srv.URL, testV1Token); resp.Diagnostics.HasError() {
		t.Errorf("v1 token rejected: %v", resp.Diagnostics)
	}
	version = "4.5.0"
	if resp, _ := configure(t, srv.URL, testV2Token); resp.Diagnostics.HasError() {
		t.Errorf("v2 token rejected on 4.5: %v", resp.Diagnostics)
	}
}
