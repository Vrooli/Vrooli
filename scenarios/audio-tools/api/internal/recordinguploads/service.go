// Package recordinguploads owns resumable, locally stored recording bytes.
package recordinguploads

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
)

const (
	ChunkBytes = 4 << 20
	MaxBytes   = 256 << 20
	openTTL    = 24 * time.Hour
	sealedTTL  = 48 * time.Hour
	receiptTTL = 48 * time.Hour
)

var (
	ErrInvalid    = errors.New("invalid recording upload parameters")
	ErrNotFound   = errors.New("recording upload not found")
	ErrConflict   = errors.New("recording upload retry differs from original")
	ErrSequence   = errors.New("recording upload chunk does not match the next sequence and size")
	ErrDigest     = errors.New("recording upload SHA-256 does not match")
	ErrIncomplete = errors.New("recording upload is incomplete")
	ErrUnsealed   = errors.New("recording upload is unsealed")
	ErrCapacity   = errors.New("recording upload storage capacity reached")
	errCorrupt    = errors.New("recording upload storage is inconsistent")
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

// OwnerKey is the same complete verified human identity tuple used by
// recording jobs. It deliberately distinguishes equal subjects from different issuers.
func OwnerKey(ctx context.Context) (string, bool) {
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok || !p.Verified || p.Kind != identity.ActorHuman || p.Subject == "" {
		return "", false
	}
	key, _ := json.Marshal([]string{string(p.Source), p.Issuer, p.Realm, p.Subject})
	return string(key), true
}

// OwnerScopeHeader fences the browser's resume metadata against an account
// change. The verified request principal still owns storage access.
const OwnerScopeHeader = "X-Audio-Recording-Scope"

type OwnerScopeKey [sha256.Size]byte

func NewOwnerScopeKey(localRootKey []byte) OwnerScopeKey {
	mac := hmac.New(sha256.New, localRootKey)
	_, _ = mac.Write([]byte("audio-tools/recording-owner-scope/v1"))
	var key OwnerScopeKey
	copy(key[:], mac.Sum(nil))
	return key
}

func (k OwnerScopeKey) For(owner string) string {
	mac := hmac.New(sha256.New, k[:])
	_, _ = mac.Write([]byte(owner))
	return hex.EncodeToString(mac.Sum(nil))
}

func MatchesOwnerScope(expected, actual string) bool {
	return hmac.Equal([]byte(expected), []byte(actual))
}

type Metadata struct {
	ID           string
	TotalBytes   int64
	Received     int64
	NextSequence int32
	SHA256       []byte
	ExpiresAt    time.Time
	Sealed       bool
	Consumed     bool
}

// Source exposes the sealed recording without exposing its ciphertext or storage path.
type Source interface {
	io.Reader
	io.ReaderAt
}

type repository interface {
	ownerScope(string) string
	begin(ctx context.Context, owner, key string, total int64, digest []byte, now time.Time) (Metadata, error)
	get(ctx context.Context, owner, id string, now time.Time) (Metadata, error)
	appendChunk(ctx context.Context, owner, id string, seq int32, data []byte, now time.Time) (Metadata, error)
	seal(ctx context.Context, owner, id string, now func() time.Time) (Metadata, error)
	remove(ctx context.Context, owner, id string) error
	sweepExpired(ctx context.Context, now time.Time) error
	withSealed(ctx context.Context, owner, id string, now time.Time, consume func(Metadata, io.Reader) error) error
	withJobSource(ctx context.Context, owner, id, jobID string, consume func(Metadata, Source) error) error
}

type Service struct {
	repo  repository
	clock schedule.Clock
}

func New(repo *SQLite, clock schedule.Clock) *Service {
	return &Service{repo: repo, clock: clock}
}

func (s *Service) OwnerScope(owner string) string { return s.repo.ownerScope(owner) }

func (s *Service) Begin(ctx context.Context, owner, key string, total int64, digest []byte) (Metadata, error) {
	requestID, err := uuid.Parse(key)
	if owner == "" || err != nil || requestID == uuid.Nil || total <= 0 || total > MaxBytes || len(digest) != sha256.Size {
		return Metadata{}, ErrInvalid
	}
	return s.repo.begin(ctx, owner, requestID.String(), total, digest, s.clock.Now())
}

func (s *Service) Get(ctx context.Context, owner, id string) (Metadata, error) {
	if owner == "" || !validID(id) {
		return Metadata{}, ErrInvalid
	}
	return s.repo.get(ctx, owner, id, s.clock.Now())
}

func (s *Service) Append(ctx context.Context, owner, id string, seq int32, data, digest []byte) (Metadata, error) {
	if owner == "" || !validID(id) || seq < 0 || len(data) == 0 || len(data) > ChunkBytes || len(digest) != sha256.Size {
		return Metadata{}, ErrInvalid
	}
	actual := sha256.Sum256(data)
	if [sha256.Size]byte(digest) != actual {
		return Metadata{}, ErrDigest
	}
	return s.repo.appendChunk(ctx, owner, id, seq, data, s.clock.Now())
}

func (s *Service) Seal(ctx context.Context, owner, id string) (Metadata, error) {
	if owner == "" || !validID(id) {
		return Metadata{}, ErrInvalid
	}
	return s.repo.seal(ctx, owner, id, s.clock.Now)
}

func (s *Service) Delete(ctx context.Context, owner, id string) error {
	if owner == "" || !validID(id) {
		return ErrInvalid
	}
	return s.repo.remove(ctx, owner, id)
}

func (s *Service) SweepExpired(ctx context.Context) error {
	return s.repo.sweepExpired(ctx, s.clock.Now())
}

// WithSealed provides an immutable, owner-bound stream of sealed bytes with at most
// one decrypted chunk in memory. Read errors must abort consumption. Explicit
// deletion or expiry can interrupt a read. No database connection is held
// between Read calls. The reader is valid only during consume.
func (s *Service) WithSealed(ctx context.Context, owner, id string, consume func(Metadata, io.Reader) error) error {
	if owner == "" || !validID(id) || consume == nil {
		return ErrInvalid
	}
	return s.repo.withSealed(ctx, owner, id, s.clock.Now(), consume)
}

func validID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id
}

// StartExpirySweep reclaims abandoned and sealed uploads even on an idle API.
// The caller stops and joins it before closing the database.
func (s *Service) StartExpirySweep(ctx context.Context, onError func(error)) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	ticker := s.clock.NewTicker(time.Hour)
	go func() {
		defer close(done)
		defer ticker.Stop()
		for {
			if err := s.SweepExpired(ctx); err != nil && ctx.Err() == nil {
				onError(err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C():
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
