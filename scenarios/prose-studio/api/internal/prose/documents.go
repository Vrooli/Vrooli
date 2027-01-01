package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// beginDocumentWrite claims a document without waiting for inference. The
// registry only contains active writers and never holds its mutex during I/O.
func (s *Service) beginDocumentWrite(id string) (func(), error) {
	s.documentMu.Lock()
	defer s.documentMu.Unlock()
	if _, active := s.activeDocuments[id]; active {
		return nil, fmt.Errorf("%w: %s", ErrDocumentBusy, id)
	}
	if s.activeDocuments == nil {
		s.activeDocuments = make(map[string]struct{})
	}
	s.activeDocuments[id] = struct{}{}
	return func() {
		s.documentMu.Lock()
		delete(s.activeDocuments, id)
		s.documentMu.Unlock()
	}, nil
}

func (s *Service) CreateDocument(ctx context.Context, doc Document, sections []Section) (Document, error) {
	if doc.BookBrief != nil {
		if err := doc.BookBrief.Validate(); err != nil {
			return Document{}, err
		}
		doc.Title = doc.BookBrief.Title
	}
	if doc.ID == "" {
		doc.ID = uuid.NewString()
	}
	release, err := s.beginDocumentWrite(doc.ID)
	if err != nil {
		return Document{}, err
	}
	defer release()
	if doc.CreatedAt.IsZero() {
		doc.CreatedAt = s.now().UTC()
	}
	doc.Status = "draft"
	if len(sections) == 0 {
		return s.generateDocument(ctx, doc, true)
	}
	if err := applyAuthoredSections(&doc, sections); err != nil {
		return Document{}, err
	}
	return s.saveAuthoredSections(ctx, doc, sections)
}

func applyAuthoredSections(doc *Document, sections []Section) error {
	if doc.BookBrief == nil {
		return nil
	}
	slots := bookBriefSlots(*doc.BookBrief, defaultTargetSectionWords)
	if len(slots) != len(sections) {
		return errors.New("book document section slots must match all brief matter and chapter intents")
	}
	doc.Outline = make([]OutlineSection, len(slots))
	for i := range sections {
		kind := sections[i].Kind
		if kind == "" {
			kind = "chapter"
		}
		if kind != slots[i].Kind || sections[i].Intent != slots[i].Intent {
			return errors.New("book document section order and intent must match brief")
		}
		sections[i].Kind = kind
		if sections[i].TargetWords <= 0 {
			sections[i].TargetWords = slots[i].TargetWords
		}
		if sections[i].Summary == "" {
			sections[i].Summary = slots[i].Summary
		}
		doc.Outline[i] = OutlineSection{Kind: kind, Intent: sections[i].Intent, Summary: sections[i].Summary, TargetWords: sections[i].TargetWords}
	}
	raw, _ := json.Marshal(doc.Outline)
	doc.OutlineText = string(raw)
	doc.SectionCount = len(sections)
	return nil
}

func (s *Service) saveAuthoredSections(ctx context.Context, doc Document, sections []Section) (Document, error) {
	for i := range sections {
		if sections[i].ID == "" {
			sections[i].ID = uuid.NewString()
		}
		sections[i].DocumentID = doc.ID
		doc.SectionIDs = append(doc.SectionIDs, sections[i].ID)
		doc.Sections = append(doc.Sections, sections[i])
		if err := s.saveSection(ctx, sections[i]); err != nil {
			return Document{}, err
		}
	}
	if err := s.saveJSON(ctx, "prose_documents", doc.ID, doc); err != nil {
		return Document{}, err
	}
	return doc, nil
}

// ListDocuments answers "what has this scenario written?", newest first.
func (s *Service) ListDocuments(ctx context.Context, limit int, status string) ([]DocumentSummary, error) {
	if limit <= 0 {
		limit = defaultDocumentListLimit
	}
	limit = min(limit, maxDocumentListLimit)
	// rowid is insertion order and is not disturbed by the repeated upserts a
	// document takes during generation, so it is the durable creation order even
	// for records written before created_at existed.
	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM prose_documents ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	wanted := strings.TrimSpace(status)
	summaries := make([]DocumentSummary, 0, limit)
	for rows.Next() {
		if len(summaries) >= limit {
			break
		}
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var doc Document
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			// One unreadable row must not hide every other document.
			continue
		}
		if wanted != "" && !strings.EqualFold(doc.Status, wanted) {
			continue
		}
		summaries = append(summaries, summarizeDocument(doc))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return summaries, nil
}

// GetDocument returns one document with its assembled text, outline, coherence,
// and provenance.
func (s *Service) GetDocument(ctx context.Context, documentID string) (Document, error) {
	if strings.TrimSpace(documentID) == "" {
		return Document{}, ErrDocumentIDRequired
	}
	var doc Document
	if err := s.loadJSON(ctx, "prose_documents", documentID, &doc); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Document{}, fmt.Errorf("%w: %s", ErrDocumentNotFound, documentID)
		}
		return Document{}, err
	}
	return doc, nil
}

// ExportBookSource reads only the durable document and its committed section
// candidates. It never generates or repairs prose during export.
func (s *Service) ExportBookSource(ctx context.Context, documentID string) (ManuscriptSource, error) {
	doc, err := s.GetDocument(ctx, documentID)
	if err != nil {
		return ManuscriptSource{}, err
	}
	texts := make(map[string]string, len(doc.Sections))
	candidates := make(map[string]Candidate, len(doc.Sections))
	for _, section := range doc.Sections {
		if section.CommittedCandidateID == "" {
			return ManuscriptSource{}, errors.New("book source export requires every section to be committed")
		}
		var candidate Candidate
		if err := s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &candidate); err != nil {
			return ManuscriptSource{}, fmt.Errorf("book source export missing committed section %s: %w", section.ID, err)
		}
		if !candidate.Committed || candidate.ID != section.CommittedCandidateID {
			return ManuscriptSource{}, fmt.Errorf("book source export requires committed candidate for section %s", section.ID)
		}
		texts[candidate.ID] = candidate.Text
		candidates[candidate.ID] = candidate
		if err := s.loadDerivedBookParts(ctx, candidate, candidates); err != nil {
			return ManuscriptSource{}, err
		}
	}
	if len(doc.Sections) == 0 {
		return ManuscriptSource{}, errors.New("book source export requires at least one committed section")
	}
	if err := s.validateStoredBookSource(ctx, doc, candidates); err != nil {
		return ManuscriptSource{}, err
	}
	return ExportManuscript(doc, texts)
}

func (s *Service) loadDerivedBookParts(ctx context.Context, candidate Candidate, candidates map[string]Candidate) error {
	partIDs := append([]string(nil), candidate.DerivedFrom...)
	if candidate.SectionAssembly != nil {
		for _, part := range candidate.SectionAssembly.Parts {
			partIDs = append(partIDs, part.CandidateID)
		}
	}
	seenParts := map[string]bool{}
	for _, partID := range partIDs {
		if partID == "" || seenParts[partID] {
			continue
		}
		seenParts[partID] = true
		part, err := s.loadCandidate(ctx, partID)
		if err != nil {
			return fmt.Errorf("book source export missing derived part candidate %s: %w", partID, err)
		}
		candidates[partID] = part
	}
	return nil
}

func summarizeDocument(doc Document) DocumentSummary {
	return DocumentSummary{
		ID:              doc.ID,
		Title:           doc.Title,
		ProfileKey:      doc.ProfileKey,
		Status:          doc.Status,
		WordCount:       doc.Provenance.WordCount,
		SectionCount:    doc.Provenance.SectionCount,
		TotalCostMicros: doc.Provenance.TotalCostMicros,
		CreatedAt:       doc.CreatedAt,
		Coherent:        coherenceVerdictPassed(doc.Coherence),
		AssetCount:      len(doc.Assets),
	}
}

// ResumeDocument continues a document from its durable outline and committed
// sections. It never regenerates a section that already has a committed
// candidate.
func (s *Service) ResumeDocument(ctx context.Context, documentID string) (Document, error) {
	release, err := s.beginDocumentWrite(documentID)
	if err != nil {
		return Document{}, err
	}
	defer release()
	var doc Document
	if err := s.loadJSON(ctx, "prose_documents", documentID, &doc); err != nil {
		return Document{}, err
	}
	return s.generateDocument(ctx, doc, false)
}

func (s *Service) resolveDocumentProfiles(ctx context.Context, doc Document) (Profile, Profile, error) {
	documentProfile, err := s.latestProfile(ctx, doc.ProfileKey)
	if err != nil {
		return Profile{}, Profile{}, err
	}
	sectionProfile := documentProfile
	if documentProfile.SectionProfileKey != "" {
		sectionProfile, err = s.latestProfile(ctx, documentProfile.SectionProfileKey)
		if err != nil {
			return Profile{}, Profile{}, err
		}
	}
	outlineKey := doc.OutlineProfileKey
	if outlineKey == "" {
		outlineKey = documentProfile.OutlineProfileKey
	}
	if outlineKey == "" {
		outlineKey = sectionProfile.OutlineProfileKey
	}
	outlineProfile := sectionProfile
	if outlineKey != "" {
		outlineProfile, err = s.latestProfile(ctx, outlineKey)
		if err != nil {
			return Profile{}, Profile{}, err
		}
	}
	outlineProfile.Sampler.Kind = samplerDirect
	outlineProfile.Sampler.K = 1
	outlineProfile.SelectionPolicy = "take_first"
	return outlineProfile, sectionProfile, nil
}
