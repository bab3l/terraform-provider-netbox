package utils

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// The VLAN IDs that NetBox accepts in a VLAN group.
const (
	minVLANID = 1
	maxVLANID = 4094
)

// VLANIDRange is a range of VLAN IDs, including the first and the last.
type VLANIDRange struct{ First, Last int32 }

var vlanIDRangePattern = regexp.MustCompile(`^(\d{1,4})(?:-(\d{1,4}))?$`)

// ParseVLANIDRange parses a range such as "100-199", or a single ID.
func ParseVLANIDRange(value string) (VLANIDRange, error) {
	match := vlanIDRangePattern.FindStringSubmatch(value)
	if match == nil {
		return VLANIDRange{}, fmt.Errorf("%q must be a range of VLAN IDs, such as \"100-199\", or one VLAN ID, such as \"100\"", value)
	}
	if match[2] == "" {
		match[2] = match[1]
	}
	first, _ := strconv.ParseInt(match[1], 10, 32)
	last, _ := strconv.ParseInt(match[2], 10, 32)
	switch {
	case first < minVLANID || last > maxVLANID:
		return VLANIDRange{}, fmt.Errorf("%q must be within %d-%d", value, minVLANID, maxVLANID)
	case first > last:
		return VLANIDRange{}, fmt.Errorf("%q must start with the lowest VLAN ID", value)
	}
	return VLANIDRange{int32(first), int32(last)}, nil
}

// String writes a range the way NetBox does.
func (r VLANIDRange) String() string {
	if r.First == r.Last {
		return strconv.Itoa(int(r.First))
	}
	return fmt.Sprintf("%d-%d", r.First, r.Last)
}

// Overlaps returns whether the ranges have a VLAN ID in common.
func (r VLANIDRange) Overlaps(other VLANIDRange) bool {
	return r.First <= other.Last && other.First <= r.Last
}

// SameVLANIDs returns whether both lists have the same VLAN IDs, whatever their
// order and however they divide them into ranges.
func SameVLANIDs(a, b []VLANIDRange) bool {
	return slices.Equal(mergeVLANIDRanges(a), mergeVLANIDRanges(b))
}

// mergeVLANIDRanges sorts ranges and joins those that touch or overlap.
func mergeVLANIDRanges(ranges []VLANIDRange) []VLANIDRange {
	var merged []VLANIDRange
	for _, r := range slices.SortedFunc(slices.Values(ranges), func(a, b VLANIDRange) int { return cmp.Compare(a.First, b.First) }) {
		if last := len(merged) - 1; last >= 0 && r.First <= merged[last].Last+1 {
			merged[last].Last = max(merged[last].Last, r.Last)
			continue
		}
		merged = append(merged, r)
	}
	return merged
}

// VLANIDRangesFromAPI converts the [first, last] pairs of the API.
func VLANIDRangesFromAPI(pairs [][]int32) []VLANIDRange {
	ranges := make([]VLANIDRange, 0, len(pairs))
	for _, pair := range pairs {
		if len(pair) == 2 {
			ranges = append(ranges, VLANIDRange{pair[0], pair[1]})
		}
	}
	return ranges
}
