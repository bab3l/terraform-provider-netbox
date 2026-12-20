package testutil

import "testing"

func TestParseMajorMinor(t *testing.T) {
	cases := []struct {
		in           string
		major, minor int
		ok           bool
	}{
		{"4.1.11", 4, 1, true},
		{"4.5", 4, 5, true},
		{"4.7.0-beta1", 4, 7, true},
		{"5.0-dev", 5, 0, true},
		{"", 0, 0, false},
		{"4", 0, 0, false},
		{"v4.1.11", 0, 0, false},
	}
	for _, c := range cases {
		major, minor, ok := parseMajorMinor(c.in)
		if major != c.major || minor != c.minor || ok != c.ok {
			t.Errorf("parseMajorMinor(%q) = %d, %d, %v; want %d, %d, %v", c.in, major, minor, ok, c.major, c.minor, c.ok)
		}
	}
}
