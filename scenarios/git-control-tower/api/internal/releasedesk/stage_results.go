package releasedesk

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"git-control-tower/internal/reviewjobs"
)

// applyStage records a finished stage job and applies its validated result.
func (s *Service) applyStage(ctx context.Context, d *Desk, snap *Snapshot, name string, job reviewjobs.Job) error {
	r := stageRun(d, name)
	run := &r
	defer func() { setStageRun(d, name, r) }()
	if run.JobID != job.ID || run.State != "running" {
		return nil
	}
	if !job.State.Terminal() {
		run.Error, run.ErrorCode, run.Retryable = job.Error, job.ErrorCode, job.Retryable
		return nil
	}
	run.Error, run.ErrorCode, run.Retryable = "", "", false
	run.FinishedAt = s.now()
	switch job.State {
	case reviewjobs.Succeeded:
		run.State = "succeeded"
	case reviewjobs.Cancelled, reviewjobs.Interrupted:
		run.State = "cancelled"
		return nil
	default:
		run.State, run.Error, run.ErrorCode, run.Retryable = "failed", job.Error, job.ErrorCode, job.Retryable
		return nil
	}
	if run.Applied {
		return nil
	}
	run.Applied = true
	task, err := decodeTask(job)
	if err != nil {
		return err
	}
	return s.applyValidatedStage(d, snap, name, job, run, task.Basis)
}

func evidenceBasis(fingerprint, manual string) string {
	if manual == "" {
		return fingerprint
	}
	return fingerprint + "/manual/" + shortDigest(manual)
}

// Section basis is drawn from the admitted packet, even if evidence changes
// while the model is writing or the proposal is waiting for review.
func sectionBasis(snap *Snapshot, section Section, admitted map[string]string) map[string]string {
	out := map[string]string{}
	keys := append([]string(nil), section.AreaKeys...)
	for _, b := range section.Blocks {
		for _, source := range b.Sources {
			key, _, _ := strings.Cut(source, "#")
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		if fp, ok := admitted[key]; ok {
			out[key] = fp
		} else if a, ok := snap.AreaByKey(key); ok {
			// Older jobs carried only repository evidence, without an override digest.
			out[key] = a.Fingerprint
		}
	}
	return out
}

// applyDraft merges a new draft into the desk. Operator-edited sections and
// an edited title are never replaced: the new text becomes a proposal.
func (s *Service) applyDraft(d *Desk, snap *Snapshot, result DraftResult, admitted map[string]string) {
	now := s.now()
	existing := map[string]Section{}
	for _, sec := range d.Draft.Sections {
		existing[sec.ID] = sec
	}
	themeAreas := map[string][]string{}
	for _, t := range d.Themes.Themes {
		themeAreas[t.ID] = t.AreaKeys
	}
	var next []Section
	place := func(fresh Section) {
		fresh.Markdown = RenderBlocks(fresh.Blocks)
		fresh.GeneratedAt = now
		if fresh.Kind == "theme" {
			fresh.AreaKeys = themeAreas[fresh.ThemeID]
		}
		fresh.Basis = sectionBasis(snap, fresh, admitted)
		if old, ok := existing[fresh.ID]; ok && old.Edited {
			old.Proposal = &Proposal{Heading: fresh.Heading, Markdown: fresh.Markdown, Blocks: fresh.Blocks, Basis: fresh.Basis, CreatedAt: now, Note: "New draft"}
			next = append(next, old)
			delete(existing, fresh.ID)
			return
		}
		delete(existing, fresh.ID)
		next = append(next, fresh)
	}
	placeDraftSections(result.Sections, d, snap, place)
	// Sections the operator edited that the new draft no longer has stay.
	var leftovers []Section
	for _, sec := range existing {
		if sec.Edited {
			leftovers = append(leftovers, sec)
		}
	}
	sort.Slice(leftovers, func(i, j int) bool { return leftovers[i].ID < leftovers[j].ID })
	d.Draft.Sections = append(next, leftovers...)
	if !d.Draft.TitleEdited {
		d.Draft.Title = result.Title
	}
	d.Draft.WrittenAt = now
	style := StyleFor(snap)
	if len(style.Examples) > 0 {
		d.Draft.Style = style.Examples[0].Version
	}
	d.addVersion("ai", "Draft written", now)
}

// retiredSection lists removed areas deterministically; no model writes it.
func retiredSection(d *Desk, snap *Snapshot) (Section, bool) {
	var blocks []Block
	for _, a := range snap.Areas {
		if a.Change != "removed" || d.mark(a.Key).Excluded {
			continue
		}
		text := fmt.Sprintf("%s was removed.", a.Label)
		blocks = append(blocks, Block{ID: fmt.Sprintf("retired-b%d", len(blocks)+1), Kind: "bullet", Text: text, Sources: []string{a.Key}})
	}
	if len(blocks) == 0 {
		return Section{}, false
	}
	keys := make([]string, 0, len(blocks))
	for _, b := range blocks {
		keys = append(keys, b.Sources[0])
	}
	intro := Block{ID: "retired-b0", Kind: "paragraph", Text: fmt.Sprintf("%d areas were retired in this release.", len(blocks))}
	if len(blocks) == 1 {
		intro.Text = "One area was retired in this release."
	}
	return Section{ID: "retired", Kind: "retired", Heading: "Retired", Blocks: append([]Block{intro}, blocks...), AreaKeys: keys}, true
}

// contributorsSection credits commit authors from the comparison.
func contributorsSection(snap *Snapshot) (Section, bool) {
	counts := map[string]int{}
	for _, c := range snap.Commits {
		if !c.Merge && strings.TrimSpace(c.Author) != "" {
			counts[c.Author]++
		}
	}
	if len(counts) == 0 {
		return Section{}, false
	}
	type author struct {
		name  string
		count int
	}
	var authors []author
	for name, n := range counts {
		authors = append(authors, author{name, n})
	}
	sort.Slice(authors, func(i, j int) bool {
		if authors[i].count != authors[j].count {
			return authors[i].count > authors[j].count
		}
		return authors[i].name < authors[j].name
	})
	var names []string
	for i, a := range authors {
		if i == 12 {
			names = append(names, fmt.Sprintf("and %d more", len(authors)-12))
			break
		}
		names = append(names, a.name)
	}
	text := "Thanks to everyone who contributed to this release: " + strings.Join(names, ", ") + "."
	return Section{ID: "contributors", Kind: "contributors", Heading: "Contributors", Blocks: []Block{{ID: "contributors-b1", Kind: "paragraph", Text: text}}}, true
}

func (s *Service) applyValidatedStage(d *Desk, snap *Snapshot, name string, job reviewjobs.Job, run *StageRun, admitted map[string]string) error {
	sectionID := strings.TrimPrefix(name, "section:")
	switch {
	case name == "themes":
		var result ThemesResult
		if err := json.Unmarshal([]byte(job.ResultJSON), &result); err != nil {
			run.State, run.Error = "failed", "The proposed themes could not be read."
			return nil
		}
		d.Themes = ThemeSet{Themes: result.Themes, ProposedAt: s.now(), Note: run.Note, Revision: d.Themes.Revision + 1}
	case name == "draft":
		var result DraftResult
		if err := json.Unmarshal([]byte(job.ResultJSON), &result); err != nil {
			run.State, run.Error = "failed", "The draft could not be read."
			return nil
		}
		s.applyDraft(d, snap, result, admitted)
	default:
		var result SectionResult
		if err := json.Unmarshal([]byte(job.ResultJSON), &result); err != nil {
			run.State, run.Error = "failed", "The regenerated section could not be read."
			return nil
		}
		if section, ok := d.section(sectionID); ok {
			section.Proposal = &Proposal{Heading: result.Heading, Markdown: RenderBlocks(result.Blocks), Blocks: result.Blocks, Basis: sectionBasis(snap, Section{AreaKeys: section.AreaKeys, Blocks: result.Blocks}, admitted), CreatedAt: s.now(), Note: run.Note}
		}
	}

	return nil
}

func placeDraftSections(sections []Section, d *Desk, snap *Snapshot, place func(Section)) {
	var tail []Section
	for _, sec := range sections {
		if sec.Kind == "getting_started" || sec.Kind == "road_ahead" {
			tail = append(tail, sec)
			continue
		}
		place(sec)
	}
	if retired, ok := retiredSection(d, snap); ok {
		place(retired)
	}
	for _, sec := range tail {
		place(sec)
	}
	if contributors, ok := contributorsSection(snap); ok {
		place(contributors)
	}
}
