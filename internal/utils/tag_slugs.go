package utils

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/bab3l/go-netbox"
)

// DecodeTagSlugs is for requests for config context profiles, and takes what
// Execute returns. NetBox 4.4 returns the tags of these, set in its UI, as slugs. go-netbox only
// decodes the objects that later releases return, so it reports an error for a
// successful request. DecodeTagSlugs then decodes the response itself, with tags
// that only have a slug.
func DecodeTagSlugs[T any](result *T, httpResp *http.Response, err error) (*T, *http.Response, error) {
	var apiErr *netbox.GenericOpenAPIError
	if err == nil || httpResp == nil || httpResp.StatusCode >= http.StatusMultipleChoices || !errors.As(err, &apiErr) {
		return result, httpResp, err
	}
	decoder := json.NewDecoder(bytes.NewReader(apiErr.Body()))
	decoder.UseNumber()
	var body map[string]any
	if decoder.Decode(&body) != nil {
		return result, httpResp, err
	}
	expandTagSlugs(body)
	if list, ok := body["results"].([]any); ok {
		for _, object := range list {
			if object, ok := object.(map[string]any); ok {
				expandTagSlugs(object)
			}
		}
	}
	encoded, encodeErr := json.Marshal(body)
	if encodeErr != nil {
		return result, httpResp, err
	}
	decoded := new(T)
	if json.Unmarshal(encoded, decoded) != nil {
		return result, httpResp, err
	}
	return decoded, httpResp, nil
}

func expandTagSlugs(object map[string]any) {
	tags, _ := object["tags"].([]any)
	for i, tag := range tags {
		if slug, ok := tag.(string); ok {
			tags[i] = map[string]any{"slug": slug}
		}
	}
}
