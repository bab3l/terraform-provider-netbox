package utils

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// An object that the client couldn't read must not end up in an error.
func TestErrorBody(t *testing.T) {
	for status, shown := range map[int]bool{200: false, 201: false, 400: true, 500: true} {
		response := func() *http.Response {
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"secret": "hunter2"}`))}
		}
		resp := response()
		defer CloseResponseBody(resp)
		messages := []string{FormatAPIError("read webhook", errors.New("bad"), resp)}

		resp = response()
		defer CloseResponseBody(resp)
		var diags diag.Diagnostics
		(&CreateErrorHandler{ResourceType: "netbox_webhook"}).HandleCreateError(context.Background(), errors.New("bad"), resp, &diags)
		messages = append(messages, diags[0].Detail())

		for _, message := range messages {
			if strings.Contains(message, "hunter2") != shown {
				t.Errorf("status %d: body shown must be %v: %s", status, shown, message)
			}
		}
	}
}
