package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/textmetrics"
)

type sectionBase struct {
	doc Document
	sec Section
	old Candidate
}

func (b *sectionBase) load(ctx context.Context, tx *sql.Tx, d DeskTarget) error {
	var docData, sectionData, oldData []byte
	err := tx.QueryRowContext(ctx, `SELECT doc.payload,s.payload,c.payload FROM prose_sections s
 JOIN prose_documents doc ON doc.id=s.document_id JOIN prose_candidates c ON c.id=s.payload->>'$.committed_candidate_id'
 WHERE s.id=? AND doc.id=? AND c.id=?`, d.SourceID, d.DocumentID, d.BaseID).Scan(&docData, &sectionData, &oldData)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrReturnChanged
	}
	if err != nil {
		return err
	}
	if json.Unmarshal(docData, &b.doc) != nil || json.Unmarshal(sectionData, &b.sec) != nil || json.Unmarshal(oldData, &b.old) != nil {
		return ErrReturnChanged
	}
	if !b.matches(d) {
		return ErrReturnChanged
	}
	return nil
}

func (b *sectionBase) matches(d DeskTarget) bool {
	return b.doc.ID == d.DocumentID && b.sec.DocumentID == d.DocumentID && b.sec.ID == d.SourceID && b.old.ID == d.BaseID && bodyDigest(b.old.Text) == d.Digest && slices.Contains(b.doc.SectionIDs, b.sec.ID)
}

// The caller holds the document write claim. Preserve generated candidates and
// their evidence. A writer edit becomes a separate derived candidate, never a
// retroactive change to the model's original words or quality measurements.
func replaceSection(ctx context.Context, tx *sql.Tx, d DeskTarget, text string) (string, error) {
	var base sectionBase
	if err := base.load(ctx, tx, d); err != nil {
		return "", err
	}
	old := base.old
	candidate := Candidate{ID: deskID(), RoundID: old.RoundID, DerivedFrom: []string{old.ID}, Text: text, Measurements: textmetrics.Analyze(text, nil),
		Eligibility: Eligibility{Eligible: true}, Committed: true, Transform: &Transform{Operation: "editorial_revision", SourceCandidate: old.ID, CreatedAt: time.Now().UTC()},
		Provenance: Provenance{Strategy: "editorial_revision", MachineGenerated: old.Provenance.MachineGenerated, Disclosure: "Edited in Prose Studio. See the source candidate for generation history."}}
	data, err := json.Marshal(candidate)
	if err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO prose_candidates(id,round_id,payload) VALUES(?,?,?)`, candidate.ID, candidate.RoundID, string(data)); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE prose_sections SET payload=json_remove(json_set(payload,'$.committed_candidate_id',?),'$.generation_run','$.part_generation_runs') WHERE id=? AND document_id=?`, candidate.ID, base.sec.ID, base.doc.ID); err != nil {
		return "", err
	}
	return candidate.ID, rebuildReadingCopy(ctx, tx, base.doc)
}

// Rebuild the exact ordered reading copy locally. Invalidate derived checks
// without calling the model or claiming that assembly has passed.
func rebuildReadingCopy(ctx context.Context, tx *sql.Tx, doc Document) error {
	sections := []json.RawMessage{}
	texts := []string{}
	for _, id := range doc.SectionIDs {
		var raw []byte
		var body sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT s.payload,c.payload->>'$.text' FROM prose_sections s LEFT JOIN prose_candidates c ON c.id=s.payload->>'$.committed_candidate_id' WHERE s.id=? AND s.document_id=?`, id, doc.ID).Scan(&raw, &body); err != nil {
			return err
		}
		sections = append(sections, raw)
		if body.Valid {
			texts = append(texts, body.String)
		}
	}
	ordered, err := json.Marshal(sections)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE prose_documents SET payload=json_remove(json_set(payload,'$.sections',json(?),'$.assembled_text',?,'$.status','draft'),'$.coherence','$.grounding','$.document_provenance') WHERE id=?`, string(ordered), strings.Join(texts, "\n\n"), doc.ID)
	return err
}
