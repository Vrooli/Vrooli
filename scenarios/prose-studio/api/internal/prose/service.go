package prose

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ErrStyleResolutionConflict  = errors.New("style_resolution_conflict")
	ErrProfileDeclared          = errors.New("profile_is_declared")
	ErrProfileUnregistered      = errors.New("profile_unregistered")
	ErrDeclarationCollision     = errors.New("declaration_key_collision")
	ErrBudgetExceeded           = errors.New("session_budget_exceeded")
	ErrContextInfeasible        = errors.New("context_window_infeasible")
	ErrEmptyQuery               = errors.New("query_is_required")
	ErrUnknownLocality          = errors.New("unknown_locality")
	ErrUnknownPrivacyClass      = errors.New("unknown_privacy_class")
	ErrUnknownTemperature       = errors.New("unknown_temperature_stance")
	ErrMalformedCandidateSet    = errors.New("malformed_candidate_set")
	ErrMalformedOutline         = errors.New("malformed_outline")
	ErrDeclarationRootMissing   = errors.New("declaration_root_missing")
	ErrDocumentIDRequired       = errors.New("document_id_is_required")
	ErrDocumentNotFound         = errors.New("document_not_found")
	ErrDocumentExists           = errors.New("document_already_exists")
	ErrDocumentBusy             = errors.New("document_busy")
	ErrDocumentNotAssembled     = errors.New("document_not_assembled")
	ErrDeliverablesUnavailable  = errors.New("deliverables_storage_unavailable")
	ErrPromptContainsIdentifier = errors.New("prompt_contains_record_identifier")
	ErrArtifactsRequired        = errors.New("source_artifacts_required")
	ErrSupportedClaimsRequired  = errors.New("supported_claim_phrases_required")
	ErrInvalidSupportedClaims   = errors.New("invalid_supported_claim_phrases")
	ErrUnknownPersistenceMode   = errors.New("unknown_persistence_mode")
	ErrCPUOnlyRouteNotLocal     = errors.New("cpu_only_requires_local_only_profile")
	ErrPrivateRouteNotLocal     = errors.New("private_ephemeral_requires_local_only_profile")
	ErrPrivateSessionResume     = errors.New("private_ephemeral_cannot_resume_session")
	ErrPrivateInferenceFailed   = errors.New("private_ephemeral_inference_failed")
)

var recordIdentifierPattern = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\b`)

const (
	prosePrivacyClass  = "CONFIDENTIAL"
	prosePrivacySource = "prose_studio.private_editorial_content"
)

type Service struct {
	db      *sql.DB
	gateway Gateway
	mu      sync.RWMutex
	now     func() time.Time
	// declarationsRoot is the scenario's own declaration root, used when a
	// reindex caller names none. Empty means no default is configured.
	declarationsRoot string

	documentMu      sync.Mutex
	activeDocuments map[string]struct{}

	// deliverablesDir is the scenario's declared deliverables storage root. It
	// is set at startup from the resolved data class, not hardcoded, so a
	// rendered deliverable lands in the owner's storage and nowhere else.
	deliverablesDir string
}

// SetDeliverablesDir points the renderer at the scenario's deliverables storage
// root. It is the owner's declared storage class, resolved at startup.
func (s *Service) SetDeliverablesDir(dir string) {
	s.deliverablesDir = dir
}

func New(db *sql.DB) *Service {
	return NewWithGateway(db, HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")})
}

func NewWithGateway(db *sql.DB, gateway Gateway) *Service {
	return &Service{db: db, gateway: gateway, now: time.Now}
}

func mergedLexicon(styles []Style) []string {
	var out []string
	for _, s := range styles {
		out = append(out, s.Lexicon...)
	}
	return out
}

func styleVersions(styles []Style) []string {
	out := make([]string, len(styles))
	for i, s := range styles {
		out[i] = fmt.Sprintf("%s@%d", s.Key, s.Version)
	}
	return out
}

func defaultAuthority(a string) string {
	if a == "" {
		return "local"
	}
	return a
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func appendUnique(xs []string, v string) []string {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

func remove(xs []string, v string) []string {
	out := xs[:0]
	for _, x := range xs {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}
func hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func generationRun(prompt string, candidate Candidate, at time.Time) BookGenerationRun {
	return BookGenerationRun{Date: at.UTC().Format(time.RFC3339), Model: candidate.Provenance.ResolvedModelRef, PromptSHA256: hash([]byte(prompt)), OutputSHA256: hash([]byte(candidate.Text))}
}

func ptrGenerationRun(run BookGenerationRun) *BookGenerationRun { return &run }

// EnsureSchema is kept as a provider method for the scenario module registry.
func EnsureSchema(db *sql.DB) error {
	for _, statement := range strings.Split(schemaSQL, ";") {
		if strings.TrimSpace(statement) != "" {
			if _, err := db.Exec(statement); err != nil {
				return err
			}
		}
	}
	return nil
}
