package releasedesk

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/provenance"
)

// AreaMarkChange carries only the fields the operator changed.
type AreaMarkChange struct {
	Highlighted   *bool
	Excluded      *bool
	ManualSummary *string
	ClearManual   bool
}

// MarkArea stars, excludes or hand-writes the summary of one area.
func (s *Service) MarkArea(ctx context.Context, repoID, id, key string, change AreaMarkChange, expected uint64) (*Desk, error) {
	return s.editDesk(ctx, repoID, id, expected, func(d *Desk, snap *Snapshot) error {
		if _, ok := snap.AreaByKey(key); !ok {
			return inputErr("area %q is not in this comparison", key)
		}
		mark := d.mark(key)
		if change.Highlighted != nil {
			mark.Highlighted = *change.Highlighted
		}
		if change.Excluded != nil {
			mark.Excluded = *change.Excluded
			if mark.Excluded {
				mark.Highlighted = false
				for i := range d.Themes.Themes {
					d.Themes.Themes[i].AreaKeys = without(d.Themes.Themes[i].AreaKeys, key)
				}
				d.Run.Areas.Pending = without(d.Run.Areas.Pending, key)
			}
		}
		if change.ClearManual {
			mark.ManualSummary, mark.ManualAt = "", time.Time{}
		}
		if change.ManualSummary != nil {
			text := strings.TrimSpace(*change.ManualSummary)
			if len(text) > 4000 {
				return inputErr("a hand-written summary is limited to 4,000 UTF-8 bytes")
			}
			mark.ManualSummary = text
			mark.ManualAt = s.now()
			if text == "" {
				mark.ManualAt = time.Time{}
			}
		}
		d.setMark(key, mark)
		return nil
	})
}

func without(list []string, drop string) []string {
	out := list[:0:0]
	for _, v := range list {
		if v != drop {
			out = append(out, v)
		}
	}
	return out
}

// UpdateThemes replaces the theme list with the operator's arrangement:
// renames, reorders, merges and area moves are all one save.
func (s *Service) UpdateThemes(ctx context.Context, repoID, id string, themes []Theme, expected uint64) (*Desk, error) {
	if len(themes) > 30 {
		return nil, inputErr("a release can have at most 30 sections")
	}
	return s.editDesk(ctx, repoID, id, expected, func(d *Desk, snap *Snapshot) error {
		previous := themesByID(d.Themes.Themes)
		used := map[string]bool{}
		ids := map[string]bool{}
		next := make([]Theme, 0, len(themes))
		for i, t := range themes {
			t.Name = clean(t.Name)
			t.Tagline = clean(t.Tagline)
			if !validThemeName(t.Name) || len(t.Tagline) > 160 {
				return inputErr("each section needs a name of at most 80 characters and a tagline of at most 160")
			}
			if t.ID == "" {
				t.ID = fmt.Sprintf("op%d-%s", d.Themes.Revision+1, shortDigest(fmt.Sprint(i, t.Name))[:6])
			}
			if ids[t.ID] {
				return inputErr("section %q appears twice", t.ID)
			}
			ids[t.ID] = true
			if err := validateAssignedAreas(snap, t.AreaKeys, used); err != nil {
				return err
			}
			old, existed := previous[t.ID]
			t.Edited = !existed || old.Edited || !sameTheme(old, t)
			next = append(next, t)
		}
		d.Themes.Themes = next
		d.Themes.OperatorMoves++
		d.Themes.Revision++
		return nil
	})
}

// EditSection saves the operator's text for a section (or the title). The
// section is marked edited, so later drafts and regenerations never replace
// it without a compare.
func (s *Service) EditSection(ctx context.Context, repoID, id, sectionID, heading, markdown string, titleOnly bool, title string, expected uint64) (*Desk, error) {
	return s.editDesk(ctx, repoID, id, expected, func(d *Desk, snap *Snapshot) error {
		now := s.now()
		if titleOnly {
			title = clean(title)
			if title == "" || len(title) > 200 {
				return inputErr("the title must be 1–200 characters")
			}
			d.Draft.Title, d.Draft.TitleEdited = title, true
			d.addVersion(editorAuthor(ctx), "Edited the title", now)
			return nil
		}
		section, ok := d.section(sectionID)
		if !ok {
			return inputErr("section %q is not in the draft", sectionID)
		}
		if len(markdown) > 40000 {
			return inputErr("a section is limited to 40,000 characters")
		}
		heading = clean(heading)
		if heading == "" {
			heading = section.Heading
		}
		blocks, _ := ParseBlocks(section.ID, markdown, section.Blocks)
		section.Heading = heading
		section.Markdown = strings.TrimSpace(markdown)
		section.Blocks = blocks
		section.PrivacyEditOnly = false
		section.Edited = true
		section.EditedAt = now
		section.Revision++
		d.recordSectionEdit(editorAuthor(ctx), heading, now)
		return nil
	})
}

// ResolveSectionProposal accepts or discards a regenerated version after the
// operator compared it with the current text.
func (s *Service) ResolveSectionProposal(ctx context.Context, repoID, id, sectionID string, accept bool, expected uint64) (*Desk, error) {
	return s.editDesk(ctx, repoID, id, expected, func(d *Desk, snap *Snapshot) error {
		section, ok := d.section(sectionID)
		if !ok || section.Proposal == nil {
			return inputErr("section %q has no new version to compare", sectionID)
		}
		if accept {
			p := section.Proposal
			section.Heading, section.Markdown, section.Blocks = p.Heading, p.Markdown, p.Blocks
			section.Edited = false
			section.PrivacyEditOnly = false
			section.GeneratedAt = p.CreatedAt
			section.Basis = p.Basis
			if section.Basis == nil {
				section.Basis = sectionBasis(snap, *section, nil)
			}
			section.Revision++
			d.addVersion("ai", "Used the new "+p.Heading, s.now())
		}
		section.Proposal = nil
		return nil
	})
}

// ResolvePrivacyFinding removes the flagged text or records that the
// operator reviewed it and keeps it. Rewording is an ordinary section edit.
func (s *Service) ResolvePrivacyFinding(ctx context.Context, repoID, id, findingID, action string, expected uint64) (*Desk, error) {
	if action != "remove" && action != "keep" {
		return nil, inputErr("action must be remove or keep")
	}
	return s.editDesk(ctx, repoID, id, expected, func(d *Desk, _ *Snapshot) error {
		var finding *Finding
		for _, f := range ScanPrivacy(&d.Draft, d.Privacy.Terms) {
			if f.ID == findingID {
				f := f
				finding = &f
				break
			}
		}
		if finding == nil {
			return inputErr("that privacy flag is no longer in the draft")
		}
		now := s.now()
		if action == "keep" {
			if d.Privacy.Kept == nil {
				d.Privacy.Kept = map[string]time.Time{}
			}
			d.Privacy.Kept[finding.ID] = now
			return nil
		}
		changed := d.removeFindingText(finding, now)
		if !changed {
			return inputErr("the flagged text could not be found; edit the section instead")
		}
		if d.Privacy.Removed == nil {
			d.Privacy.Removed = map[string]ResolvedFinding{}
		}
		d.Privacy.Removed[finding.ID] = ResolvedFinding{Category: finding.Category, Excerpt: finding.Excerpt, Section: finding.Section, Heading: finding.Heading, Message: finding.Message, At: now}
		d.addVersion(editorAuthor(ctx), "Privacy: removed "+categoryLabel(finding.Category), now)
		return nil
	})
}

func categoryLabel(c string) string {
	switch c {
	case "internal_id":
		return "an internal ID"
	case "money":
		return "a money detail"
	case "private_plan":
		return "a private plan"
	case "partner":
		return "a partner detail"
	case "contact":
		return "an email address"
	case "local_path":
		return "a local path"
	case "unsourced":
		return "an unsourced sentence"
	}
	return "a flagged detail"
}

// SetReleaseVersion records the operator's version choice. An unedited title
// follows the version.
func (s *Service) SetReleaseVersion(ctx context.Context, repoID, id, version string, expected uint64) (*Desk, error) {
	version = strings.TrimSpace(version)
	if !ValidVersion(version) {
		return nil, inputErr("versions look like v3.3.0")
	}
	return s.editDesk(ctx, repoID, id, expected, func(d *Desk, _ *Snapshot) error {
		if d.Version != "" && d.Version != version && d.Draft.Title != "" && !d.Draft.TitleEdited {
			d.Draft.Title = strings.ReplaceAll(d.Draft.Title, d.Version, version)
		}
		d.Version = version
		return nil
	})
}

// SetPrivateTerms replaces the operator's private terms for this desk.
func (s *Service) SetPrivateTerms(ctx context.Context, repoID, id string, terms []PrivateTerm, expected uint64) (*Desk, error) {
	if len(terms) > 200 {
		return nil, inputErr("at most 200 private terms")
	}
	return s.editDesk(ctx, repoID, id, expected, func(d *Desk, _ *Snapshot) error {
		var kept []PrivateTerm
		for _, t := range terms {
			t.Text = strings.TrimSpace(t.Text)
			if len(t.Text) >= 3 && len(t.Text) <= 200 {
				kept = append(kept, t)
			}
		}
		d.Privacy.Terms = kept
		return nil
	})
}

func (s *Service) editDesk(ctx context.Context, repoID, id string, expected uint64, edit func(*Desk, *Snapshot) error) (*Desk, error) {
	if err := s.mutate(ctx, repoID, id, expected, edit); err != nil {
		return nil, err
	}
	desk, _, err := s.LoadDesk(ctx, repoID, id)
	return desk, err
}

func editorAuthor(ctx context.Context) string {
	if provenance.FromContext(ctx).IsVerifiedAgent() {
		return "agent"
	}
	return "you"
}

func (d *Desk) recordSectionEdit(author, heading string, now time.Time) {
	last := len(d.Draft.Versions) - 1
	label := "Edited " + heading
	if last < 0 || d.Draft.Versions[last].Author != author || d.Draft.Versions[last].Label != label || now.Sub(d.Draft.Versions[last].CreatedAt).Minutes() > 10 {
		d.addVersion(author, label, now)
	} else {
		d.Draft.Versions[last].CreatedAt = now
	}
}

func (d *Desk) removeFindingText(finding *Finding, now time.Time) bool {
	changed := false
	if finding.Section == "title" {
		if strings.Contains(d.Draft.Title, finding.Excerpt) {
			d.Draft.Title = clean(strings.ReplaceAll(d.Draft.Title, finding.Excerpt, ""))
			d.Draft.TitleEdited = true
			changed = true
		}
	} else if section, ok := d.section(finding.Section); ok {
		changed = removeExcerpt(section, finding.Excerpt, finding.Unsourced)
		if changed {
			section.PrivacyEditOnly = !section.Edited || section.PrivacyEditOnly
			section.Edited = true
			section.EditedAt = now
			section.Revision++
		}
	}

	return changed
}

func validateAssignedAreas(snap *Snapshot, keys []string, used map[string]bool) error {
	for _, key := range keys {
		if _, ok := snap.AreaByKey(key); !ok {
			return inputErr("area %q is not in this comparison", key)
		}
		if used[key] {
			return inputErr("area %q is in two sections", key)
		}
		used[key] = true
	}

	return nil
}

func sameTheme(a, b Theme) bool {
	return a.Name == b.Name && a.Tagline == b.Tagline && slices.Equal(a.AreaKeys, b.AreaKeys)
}

func themesByID(themes []Theme) map[string]Theme {
	previous := map[string]Theme{}
	for _, t := range themes {
		previous[t.ID] = t
	}

	return previous
}
