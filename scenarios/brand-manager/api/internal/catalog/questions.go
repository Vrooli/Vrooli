package catalog

import (
	"errors"
	"fmt"
	"slices"
)

// Question describes a deployed identity check in reporting order.
type Question struct{ ID, Title, Why, Help string }

// Questions supplies the same identifiers and guidance to repair and validation.
func Questions() []Question {
	return []Question{
		{"icon", "Does it have its own icon?", "A missing or starter icon makes apps hard to tell apart.", "Choose original artwork, approve it and deliver the icon set."},
		{"tab", "Can you find it in a browser tab?", "An icon with low contrast can disappear against the tab background.", "Provide a tab icon with a contrasting background or separate light and dark variants."},
		{"name", "Does it show its real name?", "Different labels make the app hard to find after installation.", "Set service.displayName and align the phone name and page title."},
		{"link", "Does a shared link look right?", "A shared link needs enough context to identify the app.", "Provide a social preview image and populate the Open Graph title and description."},
		{"ver", "Is it the approved version?", "The installed files may differ from the approved artwork.", "Review changed files and deliver the latest approved version."},
	}
}

var ErrUnknownRule = errors.New("unknown branding question")

// ValidateRules rejects the entire selection before any edits are planned.
func ValidateRules(ids []string) error {
	questions := Questions()
	for _, id := range ids {
		if !slices.ContainsFunc(questions, func(q Question) bool { return q.ID == id }) {
			return fmt.Errorf("%w %q (choose icon, tab, name, link or ver)", ErrUnknownRule, id)
		}
	}
	return nil
}
