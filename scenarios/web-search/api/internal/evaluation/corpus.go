package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

type Corpus struct {
	Version     string       `json:"version"`
	ContentHash string       `json:"content_hash"`
	Cases       []CorpusCase `json:"cases"`
}
type CorpusCase struct {
	ID             string           `json:"id"`
	Split          string           `json:"split"`
	Task           string           `json:"task"`
	Sources        []CorpusSource   `json:"sources"`
	Questions      []CorpusQuestion `json:"questions"`
	ExpectedClaims []ExpectedClaim  `json:"expected_claims"`
	SourceChange   bool             `json:"source_change"`
	Provenance     string           `json:"provenance"`
}
type CorpusSource struct {
	ID          string `json:"id"`
	Revision    string `json:"revision"`
	Content     string `json:"content"`
	ContentHash string `json:"content_hash"`
}
type CorpusQuestion struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Required bool   `json:"required"`
}
type ExpectedClaim struct {
	ClaimID     string `json:"claim_id"`
	Text        string `json:"text"`
	Disposition string `json:"disposition"`
	SourceID    string `json:"source_id"`
	StartByte   int    `json:"start_byte"`
	EndByte     int    `json:"end_byte"`
}

func (c Corpus) Validate() error {
	if strings.TrimSpace(c.Version) == "" || strings.TrimSpace(c.ContentHash) == "" {
		return fmt.Errorf("corpus version and content hash are required")
	}
	if len(c.Cases) == 0 {
		return fmt.Errorf("corpus requires cases")
	}
	if c.ContentHash != c.ManifestHash() {
		return fmt.Errorf("corpus content hash does not match its frozen manifest")
	}
	caseIDs, contents := map[string]bool{}, map[string]string{}
	for _, item := range c.Cases {
		if err := validateCorpusCase(item, caseIDs, contents); err != nil {
			return err
		}
	}
	return nil
}

func validateCorpusCase(item CorpusCase, caseIDs map[string]bool, contents map[string]string) error {
	if item.ID == "" || caseIDs[item.ID] {
		return fmt.Errorf("case IDs must be present and unique")
	}
	caseIDs[item.ID] = true
	if err := validateCorpusCaseMetadata(item); err != nil {
		return err
	}
	if err := validateCorpusSources(item, contents); err != nil {
		return err
	}
	questions, err := validateCorpusQuestions(item)
	if err != nil {
		return err
	}
	claims, err := validateCorpusClaims(item, questions)
	if err != nil {
		return err
	}
	if err := validateRequiredCoverage(item, claims); err != nil {
		return err
	}
	if item.SourceChange && len(item.Sources) < 2 {
		return fmt.Errorf("source-change case %q requires two source revisions", item.ID)
	}
	return nil
}

func validateCorpusCaseMetadata(item CorpusCase) error {
	if item.Split != "development" && item.Split != "holdout" && item.Split != "live" {
		return fmt.Errorf("case %q has invalid split", item.ID)
	}
	if item.Provenance != "fixture" && item.Provenance != "permitted_snapshot" {
		return fmt.Errorf("case %q has invalid provenance", item.ID)
	}
	if len(item.Sources) == 0 || len(item.Questions) == 0 {
		return fmt.Errorf("case %q requires sources and questions", item.ID)
	}
	return nil
}

func validateCorpusSources(item CorpusCase, contents map[string]string) error {
	sourceIDs := map[string]bool{}
	for _, source := range item.Sources {
		if source.ID == "" || source.Revision == "" || source.Content == "" || sourceIDs[source.ID] {
			return fmt.Errorf("case %q has invalid source", item.ID)
		}
		sourceIDs[source.ID] = true
		h := sha256.Sum256([]byte(source.Content))
		hash := hex.EncodeToString(h[:])
		if source.ContentHash != hash {
			return fmt.Errorf("source %q has incorrect content hash", source.ID)
		}
		if previous, exists := contents[hash]; exists && previous != item.Split {
			return fmt.Errorf("source content is duplicated across splits")
		}
		contents[hash] = item.Split
	}
	return nil
}

func validateCorpusQuestions(item CorpusCase) (map[string]bool, error) {
	questions := map[string]bool{}
	for _, question := range item.Questions {
		if question.ID == "" || strings.TrimSpace(question.Text) == "" || questions[question.ID] {
			return nil, fmt.Errorf("case %q has invalid questions", item.ID)
		}
		questions[question.ID] = true
	}
	return questions, nil
}

func validateCorpusClaims(item CorpusCase, questions map[string]bool) (map[string]bool, error) {
	seenClaims := map[string]bool{}
	for _, claim := range item.ExpectedClaims {
		if claim.ClaimID == "" || seenClaims[claim.ClaimID] || !questions[claim.ClaimID] && len(item.ExpectedClaims) > 0 {
			return nil, fmt.Errorf("case %q has invalid expected claim identity", item.ID)
		}
		seenClaims[claim.ClaimID] = true
		if !validClaimDisposition(claim.Disposition) {
			return nil, fmt.Errorf("case %q has invalid claim disposition", item.ID)
		}
		if claim.SourceID != "" && !validClaimSupportSpan(item, claim) {
			return nil, fmt.Errorf("case %q claim %q has invalid support span", item.ID, claim.ClaimID)
		}
	}
	return seenClaims, nil
}

func validClaimDisposition(disposition string) bool {
	switch disposition {
	case "supported", "contradicted", "unresolved", "unknown":
		return true
	default:
		return false
	}
}

func validClaimSupportSpan(item CorpusCase, claim ExpectedClaim) bool {
	source, ok := sourceByID(item.Sources, claim.SourceID)
	return ok && claim.StartByte >= 0 && claim.EndByte > claim.StartByte && claim.EndByte <= len([]byte(source.Content)) && utf8.ValidString(source.Content[claim.StartByte:claim.EndByte])
}

func validateRequiredCoverage(item CorpusCase, seenClaims map[string]bool) error {
	for _, question := range item.Questions {
		if question.Required && !seenClaims[question.ID] {
			return fmt.Errorf("case %q is missing expected coverage for question %q", item.ID, question.ID)
		}
	}
	return nil
}

func (c Corpus) ManifestHash() string {
	copy := c
	copy.ContentHash = ""
	b, _ := json.Marshal(copy)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func sourceByID(sources []CorpusSource, id string) (CorpusSource, bool) {
	for _, source := range sources {
		if source.ID == id {
			return source, true
		}
	}
	return CorpusSource{}, false
}

// AnswerMatches requires the reviewed claim text, so a keyword occurrence
// cannot pass as a correct answer.
func AnswerMatches(expected, actual string) bool {
	return strings.TrimSpace(expected) != "" && strings.TrimSpace(expected) == strings.TrimSpace(actual)
}
