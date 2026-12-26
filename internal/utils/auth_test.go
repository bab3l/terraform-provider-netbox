package utils

import "testing"

func TestAuthorizationHeader(t *testing.T) {
	for _, tc := range []struct {
		name, token, want string
		v2                bool
	}{
		{"v1", "0123456789abcdef0123456789abcdef01234567", "Token 0123456789abcdef0123456789abcdef01234567", false},
		{"v2", "nbt_exampleKey12.exampleSecret", "Bearer nbt_exampleKey12.exampleSecret", true},
		{"prefix not at the start", "0123nbt_.", "Token 0123nbt_.", false},
		{"prefix is case-sensitive", "NBT_exampleKey12.exampleSecret", "Token NBT_exampleKey12.exampleSecret", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := AuthorizationHeader(tc.token); got != tc.want {
				t.Errorf("AuthorizationHeader() = %q, want %q", got, tc.want)
			}
			if got := IsV2Token(tc.token); got != tc.v2 {
				t.Errorf("IsV2Token() = %v, want %v", got, tc.v2)
			}
		})
	}
}
