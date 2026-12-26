package netboxlookup

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

type fakeObject int32

func (o fakeObject) GetId() int32 { return int32(o) }

// fakeConfig knows objects 1 ("one"), and 2 and 3, which share the name "dup".
// ID 500 and the name "broken" fail the way an unavailable server does.
func fakeConfig() LookupConfig[fakeObject, struct{}] {
	return LookupConfig[fakeObject, struct{}]{
		ResourceName: "Thing",
		RetrieveByID: func(_ context.Context, id int32) (fakeObject, *http.Response, error) {
			switch {
			case id >= 1 && id <= 3:
				return fakeObject(id), &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
			case id == 500:
				return 0, nil, errors.New("connection refused")
			default:
				return 0, &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, errors.New("404 Not Found")
			}
		},
		ListBySlug: func(_ context.Context, name string) ([]fakeObject, *http.Response, error) {
			ok := &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}
			switch name {
			case "one":
				return []fakeObject{1}, ok, nil
			case "dup":
				return []fakeObject{2, 3}, ok, nil
			case "broken":
				return nil, nil, errors.New("connection refused")
			default:
				return nil, ok, nil
			}
		},
	}
}

func TestResolveID(t *testing.T) {
	for value, want := range map[string]struct {
		id      int32
		found   bool
		wantErr bool
	}{
		"1":      {id: 1, found: true},
		"one":    {id: 1, found: true},
		"99":     {},
		"absent": {},
		"dup":    {wantErr: true},
		"500":    {wantErr: true},
		"broken": {wantErr: true},
	} {
		id, found, diags := ResolveID(context.Background(), value, fakeConfig())
		if id != want.id || found != want.found || diags.HasError() != want.wantErr {
			t.Errorf("ResolveID(%q) = %d, %t, %v; want %+v", value, id, found, diags, want)
		}
	}
}

func TestNamesID(t *testing.T) {
	for _, tc := range []struct {
		value   string
		id      int32
		want    bool
		wantErr bool
	}{
		{value: "1", id: 1, want: true},
		{value: "2", id: 1},
		{value: "one", id: 1, want: true},
		{value: "one", id: 2},
		{value: "dup", id: 3, want: true},
		{value: "dup", id: 1},
		{value: "absent", id: 1},
		{value: "broken", id: 1, wantErr: true},
	} {
		got, diags := NamesID(context.Background(), tc.value, tc.id, fakeConfig())
		if got != tc.want || diags.HasError() != tc.wantErr {
			t.Errorf("NamesID(%q, %d) = %t, %v; want %+v", tc.value, tc.id, got, diags, tc)
		}
	}
}
