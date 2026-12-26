package utils

import "strings"

// v2TokenPrefix starts every v2 API token: nbt_<key>.<secret>.
const v2TokenPrefix = "nbt_"

// IsV2Token reports whether token is a NetBox v2 API token (NetBox 4.5+). v1
// tokens are 40 characters without a prefix. NetBox tells them apart the same
// way.
func IsV2Token(token string) bool {
	return strings.HasPrefix(token, v2TokenPrefix)
}

// AuthorizationHeader returns the Authorization header value for a NetBox API
// token: "Bearer <token>" for v2 tokens, "Token <token>" for v1 tokens. NetBox
// deprecated v1 tokens in 4.6 and removes them in 5.0.
func AuthorizationHeader(token string) string {
	if IsV2Token(token) {
		return "Bearer " + token
	}
	return "Token " + token
}
