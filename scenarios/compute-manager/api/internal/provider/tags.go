package provider

import (
	"slices"
	"strings"
)

// TagList turns our label map into the flat "key:value" names that providers
// whose tags are names rather than a label map accept. Sorted, so two runs
// make the same request.
func TagList(tags map[string]string) []string {
	out := make([]string, 0, len(tags))
	for key, value := range tags {
		out = append(out, key+":"+value)
	}
	slices.Sort(out)
	return out
}

// ParseTags reads back the "key:value" names. A name without a colon is not
// ours and is left out.
func ParseTags(tags []string) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	out := make(map[string]string, len(tags))
	for _, tag := range tags {
		if key, value, ok := strings.Cut(tag, ":"); ok && key != "" {
			out[key] = value
		}
	}
	return out
}
