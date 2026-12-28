package driver

import "errors"

var ErrNavigationUnavailable = errors.New("navigation_unavailable")

type NavigationEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

type NavigationHistory struct {
	Entries      []NavigationEntry `json:"entries"`
	CurrentIndex int               `json:"currentIndex"`
}

// NavigationHistory converts the recorder's nearest-first stacks into browser order.
func (s *NavigationStackResponse) NavigationHistory() (*NavigationHistory, error) {
	if s == nil || s.Current == nil {
		return nil, ErrNavigationUnavailable
	}
	h := &NavigationHistory{CurrentIndex: len(s.BackStack)}
	appendEntry := func(entry NavigationStackEntry) {
		h.Entries = append(h.Entries, NavigationEntry{ID: entry.EntryID, Title: entry.Title, URL: entry.URL})
	}
	for i := len(s.BackStack) - 1; i >= 0; i-- {
		appendEntry(s.BackStack[i])
	}
	appendEntry(*s.Current)
	for _, entry := range s.ForwardStack {
		appendEntry(entry)
	}
	for _, entry := range h.Entries {
		if entry.ID == "" {
			return nil, ErrNavigationUnavailable
		}
	}
	return h, nil
}
