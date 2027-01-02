// Package publications owns the explicit release of journal artifacts and
// tracks the current version and withdrawal independently of source access.
package publications

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"source-ledger/internal/journal"
	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"

	"github.com/google/uuid"
)

const maxBodyBytes = 4 << 20

var (
	ErrInvalid  = errors.New("invalid publication request")
	ErrNotFound = errors.New("publication or selected entry not found")
	ErrConflict = errors.New("publication state or idempotency key changed")
)

type State string

const (
	Available   State = "available"
	Withdrawn   State = "withdrawn"
	Unavailable State = "unavailable"
)

type Receipt struct {
	ID              string
	Revision        int64
	ArtifactVersion int64
	State           State
	ChangedAt       time.Time
}

type Artifact struct {
	Body, BodySHA256, ReuseTerms, RightsBasis string
	Publisher                                 sourcepolicy.Submitter
	Source                                    sourcepolicy.Reference
}

type Current struct {
	Receipt  Receipt
	Artifact *Artifact
}

type Command struct {
	Scope, PublicationID, RequestKey string
	ExpectedRevision                 int64
	Actor                            sourcepolicy.Submitter
}

type Publish struct {
	Command
	EntryID, ExpectedBodySHA256, ReuseTerms, RightsBasis string
	IncludeSourceReference                               bool
}

type Withdraw struct {
	Command
	Reason string
}

type event struct {
	Receipt
	Scope, RequestKey, Fingerprint, EntryID, Reason string
	Actor                                           sourcepolicy.Submitter
}

type journalReader interface {
	Get(context.Context, string, int) (journal.Entry, error)
}

type Service struct {
	repository Repository
	journal    journalReader
	now        func() time.Time
}

func NewService(repository Repository, entries journalReader, now func() time.Time) *Service {
	return &Service{repository: repository, journal: entries, now: now}
}

func (s *Service) Publish(ctx context.Context, req Publish) (Receipt, error) {
	if !req.valid() || !validText(req.EntryID, 256) || !validDigest(req.ExpectedBodySHA256) ||
		!validText(req.ReuseTerms, 4096) || !validText(req.RightsBasis, 2048) {
		return Receipt{}, ErrInvalid
	}
	fingerprint, err := commandFingerprint("publish", req.Command,
		req.EntryID, req.ExpectedBodySHA256, req.ReuseTerms, req.RightsBasis, req.IncludeSourceReference)
	if err != nil {
		return Receipt{}, err
	}
	existing, err := s.repository.Request(ctx, req.Scope, req.RequestKey, fingerprint)
	if !errors.Is(err, ErrNotFound) {
		return existing, err
	}
	entry, err := s.journal.Get(policy.WithScope(ctx, req.Scope), req.EntryID, maxBodyBytes)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, ErrNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	if entry.Body == "" || len(entry.Body) > maxBodyBytes || !utf8.ValidString(entry.Body) {
		return Receipt{}, fmt.Errorf("%w: body must be nonempty UTF-8 and at most 4 MiB", ErrInvalid)
	}
	digest := sha256.Sum256([]byte(entry.Body))
	if hex.EncodeToString(digest[:]) != req.ExpectedBodySHA256 {
		return Receipt{}, fmt.Errorf("%w: selected body digest does not match", ErrConflict)
	}
	artifact := Artifact{
		Body: entry.Body, BodySHA256: req.ExpectedBodySHA256,
		ReuseTerms: req.ReuseTerms, RightsBasis: req.RightsBasis, Publisher: req.Actor,
	}
	if req.IncludeSourceReference {
		artifact.Source = entry.Source
	}
	id := req.PublicationID
	if id == "" {
		generated, err := uuid.NewRandom()
		if err != nil {
			return Receipt{}, fmt.Errorf("generate publication ID: %w", err)
		}
		id = generated.String()
	}
	ev := event{
		Receipt: Receipt{
			ID: id, Revision: req.ExpectedRevision + 1, ArtifactVersion: req.ExpectedRevision + 1,
			State: Available, ChangedAt: s.now().UTC(),
		},
		Scope: req.Scope, RequestKey: req.RequestKey, Fingerprint: fingerprint,
		EntryID: req.EntryID, Actor: req.Actor,
	}
	return s.repository.Commit(ctx, ev, &artifact)
}

func (s *Service) Withdraw(ctx context.Context, req Withdraw) (Receipt, error) {
	if !req.valid() || req.PublicationID == "" || !validText(req.Reason, 2048) {
		return Receipt{}, ErrInvalid
	}
	fingerprint, err := commandFingerprint("withdraw", req.Command, req.Reason)
	if err != nil {
		return Receipt{}, err
	}
	ev := event{
		Receipt: Receipt{
			ID: req.PublicationID, Revision: req.ExpectedRevision + 1, ArtifactVersion: req.ExpectedRevision,
			State: Withdrawn, ChangedAt: s.now().UTC(),
		},
		Scope: req.Scope, RequestKey: req.RequestKey, Fingerprint: fingerprint,
		Reason: req.Reason, Actor: req.Actor,
	}
	return s.repository.Commit(ctx, ev, nil)
}

func (s *Service) Current(ctx context.Context, id string) (Current, error) {
	if !ValidID(id) {
		return Current{}, ErrInvalid
	}
	current, err := s.repository.Current(ctx, id)
	if err != nil {
		return Current{}, err
	}
	if current.Artifact != nil {
		digest := sha256.Sum256([]byte(current.Artifact.Body))
		if hex.EncodeToString(digest[:]) != current.Artifact.BodySHA256 {
			return Current{}, errors.New("published artifact digest does not match stored bytes")
		}
	}
	return current, nil
}

// ConfirmCurrent checks the release decision again after the candidate
// response has been built. A caller can retry if the current view changed.
func (s *Service) ConfirmCurrent(ctx context.Context, receipt Receipt) error {
	latest, err := s.repository.CurrentReceipt(ctx, receipt.ID)
	if err != nil {
		return err
	}
	if latest.Revision != receipt.Revision || latest.State != receipt.State {
		return ErrConflict
	}
	return nil
}

func (c Command) valid() bool {
	if !validText(c.Scope, 256) || !validText(c.RequestKey, 256) || c.Actor.PrincipalID == "" ||
		c.ExpectedRevision < 0 || c.ExpectedRevision == math.MaxInt64 {
		return false
	}
	return (c.ExpectedRevision == 0 && c.PublicationID == "") ||
		(c.ExpectedRevision > 0 && ValidID(c.PublicationID))
}

func ValidID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.Version() == 4 && parsed.Variant() == uuid.RFC4122 && id == parsed.String()
}

func validDigest(digest string) bool {
	if len(digest) != sha256.Size*2 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func validText(value string, limit int) bool {
	return value != "" && len(value) <= limit && strings.TrimSpace(value) == value &&
		utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func commandFingerprint(kind string, command Command, fields ...any) (string, error) {
	// Keep this encoding stable across deployments so a command interrupted
	// by a restart or upgrade still replays its original receipt.
	data, err := json.Marshal(append([]any{
		"v1", kind, command.Scope, command.PublicationID, command.RequestKey, command.ExpectedRevision, command.Actor.PrincipalID,
	}, fields...))
	if err != nil {
		return "", fmt.Errorf("encode publication command: %w", err)
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
