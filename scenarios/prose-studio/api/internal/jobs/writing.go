package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// WritingMaterial is a snapshot of only the records chosen for this brief.
// A posting describes the employer's needs and cannot establish applicant facts.
type WritingMaterial struct {
	Opening *Opening `json:"opening,omitempty"`
	Facts   []Fact   `json:"facts,omitempty"`
}

func WritingSelection(ctx context.Context, db *sql.DB, openingID string, ids []string) (*WritingMaterial, error) {
	if openingID == "" && len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > 32 {
		return nil, errors.New("select up to 32 facts")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var material WritingMaterial
	material.Opening, err = selectedOpening(ctx, tx, openingID)
	if err != nil {
		return nil, err
	}
	material.Facts, err = selectedFacts(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(material)
	if err != nil {
		return nil, err
	}
	if len(raw) > 64000 {
		return nil, errors.New("selected material exceeds 64 KB. Choose fewer facts or a shorter posting")
	}
	return &material, tx.Commit()
}

func selectedOpening(ctx context.Context, tx *sql.Tx, openingID string) (*Opening, error) {
	var opening *Opening
	if openingID == "" {
		return nil, nil
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT payload FROM job_openings WHERE id=?", openingID).Scan(&raw); err != nil {
		return nil, fmt.Errorf("load selected opening: %w", err)
	}
	if err := json.Unmarshal(raw, &opening); err != nil {
		return nil, err
	}
	return opening, nil
}

func selectedFacts(ctx context.Context, tx *sql.Tx, ids []string) ([]Fact, error) {
	var facts []Fact
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			return nil, errors.New("select distinct saved facts")
		}
		seen[id] = true
		var raw []byte
		if err := tx.QueryRowContext(ctx, "SELECT payload FROM job_facts WHERE id=?", id).Scan(&raw); err != nil {
			return nil, fmt.Errorf("load selected fact %q: %w", id, err)
		}
		var f Fact
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, err
		}
		facts = append(facts, f)
	}
	return facts, nil
}

type ClaimReview struct {
	Text    string   `json:"text"`
	FactIDs []string `json:"factIds"`
}

var sentences = regexp.MustCompile(`[.!?]+(?:\s+|$)|\n+`)
var quantities = regexp.MustCompile(`[$€£]?\d+(?:[,.]\d+)*(?:%|[xXkKmM])?`)

func ReviewClaims(text string, facts []Fact) []ClaimReview {
	var reviews []ClaimReview
	for _, sentence := range sentences.Split(text, -1) {
		sentence = strings.TrimSpace(sentence)
		if sentence == "" || (!claimSignal.MatchString(sentence) && !quantities.MatchString(sentence)) {
			continue
		}
		review := ClaimReview{Text: sentence, FactIDs: []string{}}
		for _, f := range facts {
			if supportedByFacts(sentence, f.Content) {
				review.FactIDs = append(review.FactIDs, f.ID)
			}
		}
		reviews = append(reviews, review)
	}
	return reviews
}

// A count of flows tested is not a count of issues discovered. For counted
// nouns, require the same surrounding words in one selected fact. This deliberately
// favors flagging paraphrases over accepting a changed metric.
var precedingWord = regexp.MustCompile(`([\pL]+)[ \t]+$`)
var countedNoun = regexp.MustCompile(`^[[:space:]-]+([\pL]+)(?:[[:space:]-]+([\pL]+))?`)

func quantityAnchors(text string) map[string]bool {
	text = strings.ToLower(strings.ReplaceAll(text, "*", ""))
	out := map[string]bool{}
	for _, loc := range quantities.FindAllStringIndex(text, -1) {
		key := text[loc[0]:loc[1]]
		if follow := countedNoun.FindStringSubmatch(text[loc[1]:]); follow != nil {
			for _, w := range follow[1:] {
				switch w {
				case "", "of", "in", "and", "using", "with", "to", "for", "on", "from", "by", "at", "as", "the", "a", "an", "during", "through", "that", "which", "where", "or", "is", "was", "were", "per":
				default:
					key += " " + w
					continue
				}
				break
			}
		}
		if before := precedingWord.FindStringSubmatch(text[:loc[0]]); before != nil {
			key = before[1] + " " + key
		}
		out[key] = true
	}
	return out
}

func UnmatchedQuantities(drafts []string, material *WritingMaterial) []string {
	if material == nil || len(material.Facts) == 0 {
		return nil
	}
	var unmatched []string
	for _, draft := range drafts {
		for _, claim := range ReviewClaims(draft, material.Facts) {
			if len(claim.FactIDs) == 0 && quantities.MatchString(claim.Text) {
				unmatched = append(unmatched, claim.Text)
			}
		}
	}
	return unmatched
}
