package prose

import (
	"context"
	"errors"
	"strings"
)

// Exact, unique source text anchors the edit even when the user has changed
// the saved draft in the editor. Never guess which occurrence was intended.
func validatePassage(source, phrase string) error {
	if strings.TrimSpace(phrase) == "" || strings.ContainsAny(phrase, "\r\n\t*|[]") {
		return errors.New("choose plain text within one line, excluding formatting markers")
	}
	start := strings.Index(source, phrase)
	if start < 0 || start != strings.LastIndex(source, phrase) {
		return errors.New("choose an exact passage that occurs once in this draft")
	}
	prefix := source[:start]
	line := prefix[strings.LastIndexByte(prefix, '\n')+1:]
	if strings.HasPrefix(line, "[[") || strings.HasPrefix(phrase, "•") || strings.HasPrefix(phrase, "#") {
		return errors.New("exclude document markers from the passage")
	}
	return validateLinkBoundary(line, phrase)
}

func validateLinkBoundary(line, phrase string) error {
	if strings.HasSuffix(line, "]") && strings.HasPrefix(phrase, "(") {
		return errors.New("exclude link syntax from the passage")
	}
	if pos := strings.LastIndex(line, "]("); pos >= 0 && !strings.Contains(line[pos:], ")") {
		return errors.New("edit the link destination with the link tool")
	}
	return nil
}

func (s *Studio) editPassage(ctx context.Context, r *Run, role, instructions, input string) error {
	// Run the same evidence and editorial review on the replacement. Keep
	// fragments out of the saved draft list even if a later check fails.
	part := *r
	part.Drafts = nil
	part.Timing = nil
	instructions += "\nThis is an edit inside an existing document. The draft field contains only the selected passage. Preserve its meaning and attribution. Apply guidance only to this passage."
	err := s.draft(ctx, &part, role, instructions, input)
	r.Steps, r.Guidance, r.Model = part.Steps, part.Guidance, part.Model
	if err != nil {
		return err
	}
	phrase := *r.Request.Passage
	before, after, found := strings.Cut(r.Request.Draft, phrase)
	if !found {
		return errors.New("passage no longer matches the draft")
	}
	for i, replacement := range part.Drafts {
		if strings.ContainsAny(replacement, "\r\n\t*|[]") || strings.HasPrefix(replacement, "# ") || strings.HasPrefix(replacement, "• ") {
			return errors.New("the replacement changed document formatting. Try a shorter passage or edit manually")
		}
		part.Drafts[i] = before + replacement + after
	}
	r.Drafts = part.Drafts
	return r.Timing.check(r.Drafts)
}
