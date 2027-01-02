package backlog

import "strings"

// DisplayTitle returns a backlog item's trimmed title, or its name when the
// title is empty or contains only whitespace.
func DisplayTitle(item BacklogItem) string {
	if title := strings.TrimSpace(item.Title); title != "" {
		return title
	}
	return item.Name
}
