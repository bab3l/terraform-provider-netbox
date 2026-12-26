package utils

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Conversions for custom field types that NetBox returns in another form than
// they are written. The ...ForAPI functions pass on a value they can't read, so
// that NetBox rejects it with its own error. The ...FromAPI functions keep the
// configured spelling if it means the same as what NetBox returned.

// parseDecimal reads a finite decimal number.
func parseDecimal(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// formatDecimal returns the shortest decimal that reads as f, without exponent.
func formatDecimal(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func decimalForAPI(value string) interface{} {
	if f, ok := parseDecimal(value); ok {
		return f
	}
	return value
}

func decimalFromAPI(value interface{}, configured string) string {
	var got float64
	switch v := value.(type) {
	case float64:
		got = v
	case string: // NetBox keeps a decimal that was written as a string
		f, ok := parseDecimal(v)
		if !ok {
			return strings.TrimSpace(v)
		}
		got = f
	default:
		return fmt.Sprintf("%v", v)
	}
	if f, ok := parseDecimal(configured); ok && f == got {
		return configured
	}
	return formatDecimal(got)
}

// datetimeLayouts are ISO 8601 forms NetBox accepts. Each also reads fractional
// seconds, where it has seconds. zoned tells whether it includes a UTC offset.
var datetimeLayouts = []struct {
	layout string
	zoned  bool
}{
	{"2006-01-02T15:04:05Z07:00", true},
	{"2006-01-02T15:04:05", false},
	{"2006-01-02T15:04Z07:00", true},
	{"2006-01-02T15:04", false},
	{"2006-01-02", false},
}

func parseDatetime(s string) (t time.Time, zoned, ok bool) {
	s = strings.Replace(strings.TrimSpace(s), " ", "T", 1)
	for _, l := range datetimeLayouts {
		if t, err := time.Parse(l.layout, s); err == nil {
			return t, l.zoned, true
		}
	}
	return time.Time{}, false, false
}

// datetimeFromAPI: NetBox returns 2026-01-02T03:04:05 for "2026-01-02 03:04:05",
// and Z for an offset of +00:00.
func datetimeFromAPI(value interface{}, configured string) string {
	got := strings.TrimSpace(fmt.Sprintf("%v", value))
	gotTime, gotZoned, ok := parseDatetime(got)
	if !ok {
		return got
	}
	if t, zoned, ok := parseDatetime(configured); ok && zoned == gotZoned && t.Equal(gotTime) {
		return configured
	}
	return got
}

// objectIDForAPI returns the ID of the object an object custom field refers to.
func objectIDForAPI(value string) interface{} {
	if id, err := ParseID(strings.TrimSpace(value)); err == nil {
		return id
	}
	return value
}

// objectIDsForAPI reads the value of a multiobject custom field, a JSON list of
// IDs. The IDs may be strings, as the id attributes of resources are.
func objectIDsForAPI(value string) interface{} {
	if ids, ok := parseObjectIDs(value); ok {
		return ids
	}
	return value
}

func parseObjectIDs(value string) ([]int64, bool) {
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(value), &items); err != nil || items == nil {
		return nil, false
	}
	ids := make([]int64, len(items))
	for i, item := range items {
		id, err := ParseID(strings.Trim(string(item), `"`))
		if err != nil {
			return nil, false
		}
		ids[i] = id
	}
	return ids, true
}

// nestedObjectID returns the ID of a related object, given as {"id": 5, "url":
// ..., "display": ...} in a field's value or as the bare ID in its default.
func nestedObjectID(value interface{}) (int64, bool) {
	if id, ok := value.(float64); ok {
		return int64(id), true
	}
	object, ok := value.(map[string]interface{})
	if !ok {
		return 0, false
	}
	id, ok := object["id"].(float64)
	return int64(id), ok
}

func objectIDFromAPI(value interface{}, configured string) string {
	got, ok := nestedObjectID(value)
	if !ok {
		return fmt.Sprintf("%v", value)
	}
	if id, err := ParseID(strings.TrimSpace(configured)); err == nil && id == got {
		return configured
	}
	return strconv.FormatInt(got, 10)
}

// objectIDsFromAPI returns the IDs as a JSON list. NetBox returns the objects in
// its own order and without duplicates, so neither is a difference.
func objectIDsFromAPI(value interface{}, configured string) string {
	list, ok := value.([]interface{})
	if !ok {
		return fmt.Sprintf("%v", value)
	}
	got := make([]int64, len(list))
	for i, item := range list {
		if got[i], ok = nestedObjectID(item); !ok {
			return fmt.Sprintf("%v", value)
		}
	}
	slices.Sort(got)
	if ids, ok := parseObjectIDs(configured); ok {
		slices.Sort(ids)
		if slices.Equal(slices.Compact(ids), got) {
			return configured
		}
	}
	text, err := json.Marshal(got)
	if err != nil {
		return ""
	}
	return string(text)
}
