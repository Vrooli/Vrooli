// Package voiceclone owns the separate, local reference-audio audition boundary.
package voiceclone

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

const (
	Purpose  = "audio-tools.local.voice-clone-audition"
	Provider = "sopro-tts"
	Model    = "sopro-v2-turbo-voice-cloning"

	approvalLifetime = 2 * time.Minute
	maxApprovals     = 64
)

var (
	ErrConsent = errors.New("voice audition approval is missing, invalid, expired, used, or revoked")
	ErrBusy    = errors.New("voice audition capacity is unavailable")
	ErrInput   = errors.New("invalid local voice audition input")

	sourceID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// Scope is the exact subject of the separate human approval action. SHA256
// identifies the received mono PCM16 bytes, before any engine transformation.
type Scope struct {
	Purpose, Provider, Model, ReferenceID string
	SHA256                                [sha256.Size]byte
}

func (s Scope) valid() bool {
	return s.Purpose == Purpose && s.Provider == Provider && s.Model == Model &&
		sourceID.MatchString(s.ReferenceID) && s.SHA256 != ([sha256.Size]byte{})
}

// Receipt is a bearer secret. Only its digest lives in the owner process.
type Receipt struct {
	Token     string
	ExpiresAt time.Time
}

type approver struct {
	subject, issuer, realm string
	source                 identity.AuthSource
}

func human(ctx context.Context, now time.Time) (approver, error) {
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || p.Source == identity.SourceUnknown ||
		p.Source == "" || p.Source == identity.SourceUIFailOpen ||
		(!p.ExpiresAt.IsZero() && !now.Before(p.ExpiresAt)) || ctx.Err() != nil {
		return approver{}, ErrConsent
	}
	return approver{p.Subject, p.Issuer, p.Realm, p.Source}, nil
}

type consentScope interface {
	comparable
	valid() bool
}

type approval[S consentScope] struct {
	human     approver
	scope     S
	expiresAt time.Time
	timer     *time.Timer
	cancel    context.CancelFunc
}

type authority[S consentScope] struct {
	mu        sync.Mutex
	clock     func() time.Time
	approvals map[[sha256.Size]byte]*approval[S]
	closed    bool
}

func newAuthority[S consentScope]() *authority[S] {
	return &authority[S]{clock: time.Now, approvals: make(map[[sha256.Size]byte]*approval[S])}
}

func (a *authority[S]) approve(ctx context.Context, scope S) (Receipt, error) {
	now := a.clock()
	who, err := human(ctx, now)
	if err != nil {
		return Receipt{}, err
	}
	if !scope.valid() {
		return Receipt{}, ErrInput
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Receipt{}, ErrConsent
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	clear(secret[:])
	key := sha256.Sum256([]byte(token))

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || len(a.approvals) >= maxApprovals {
		return Receipt{}, ErrBusy
	}
	expires := now.Add(approvalLifetime)
	grant := &approval[S]{human: who, scope: scope, expiresAt: expires}
	grant.timer = time.AfterFunc(approvalLifetime, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.remove(key)
	})
	a.approvals[key] = grant
	return Receipt{Token: token, ExpiresAt: expires}, nil
}

func receiptKey(token string) ([sha256.Size]byte, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return [sha256.Size]byte{}, ErrConsent
	}
	return sha256.Sum256([]byte(token)), nil
}

func (a *authority[S]) begin(ctx context.Context, key [sha256.Size]byte, scope S) (context.Context, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clock()
	who, err := human(ctx, now)
	grant := a.approvals[key]
	if err != nil || grant == nil || grant.human != who || grant.scope != scope ||
		grant.cancel != nil || !now.Before(grant.expiresAt) {
		return nil, ErrConsent
	}
	run, cancel := context.WithDeadline(ctx, grant.expiresAt)
	grant.cancel = cancel
	return run, nil
}

func (a *authority[S]) commit(ctx context.Context, key [sha256.Size]byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	grant := a.approvals[key]
	now := a.clock()
	who, err := human(ctx, now)
	if err != nil || grant == nil || grant.cancel == nil || grant.human != who || !now.Before(grant.expiresAt) {
		return ErrConsent
	}
	// Egress and revocation share this lock. Whichever happens first has
	// authority over the decision, and every committed approval is spent.
	a.remove(key)
	return nil
}

func (a *authority[S]) revoke(ctx context.Context, token string) error {
	key, err := receiptKey(token)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	who, err := human(ctx, a.clock())
	grant := a.approvals[key]
	if err != nil || grant == nil || grant.human != who {
		return ErrConsent
	}
	a.remove(key)
	return nil
}

// remove is called with mu held.
func (a *authority[S]) remove(key [sha256.Size]byte) {
	if grant := a.approvals[key]; grant != nil {
		delete(a.approvals, key)
		grant.timer.Stop()
		if grant.cancel != nil {
			grant.cancel()
		}
		*grant = approval[S]{}
	}
}

func (a *authority[S]) discard(key [sha256.Size]byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.remove(key)
}

func (a *authority[S]) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	for key := range a.approvals {
		a.remove(key)
	}
}
