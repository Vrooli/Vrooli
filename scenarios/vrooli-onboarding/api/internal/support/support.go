// Package support says whether this person supports Vrooli and decides when the
// balloon may pass. The record itself is the website's, shared by every app.
package support

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

const (
	fileName = "support.json"
	// invitationGap keeps the balloon to twice in any year.
	invitationGap = 183 * 24 * time.Hour
	// amountsAge is how long the website's list is taken as current, and
	// amountsRetry how long a failure to get it is.
	amountsAge   = time.Hour
	amountsRetry = 5 * time.Minute
	askTimeout   = 3 * time.Second
)

// Account is the shared supporter record and the website behind it.
type Account interface {
	Current(context.Context) (entitlementclient.Support, error)
	Refresh(context.Context) (entitlementclient.Support, error)
	SignedIn(context.Context) bool
	Amounts(context.Context) ([]monetization.SupportAmount, error)
}

// View is the answer to "do I support Vrooli".
type View struct {
	Support   entitlementclient.Support
	Amounts   []monetization.SupportAmount
	MayInvite bool
	SignedIn  bool
}

type invitation struct {
	LastSeen time.Time `json:"last_seen,omitzero"`
	Never    bool      `json:"never,omitempty"`
}

// Service answers SupportService.
type Service struct {
	// Account is nil when this computer has no credential store: nobody is
	// signed in and no page asks.
	Account Account
	// NeedsPerson reports whether something waits for the person. The balloon
	// never passes then.
	NeedsPerson func(context.Context) (bool, error)
	Dir         func(context.Context) (string, error)
	Now         func() time.Time

	mu         sync.Mutex
	amounts    []monetization.SupportAmount
	amountsTil time.Time
}

// Get answers from the shared record. It asks the website only briefly and
// seldom: a day-old record, and the list of amounts.
func (s *Service) Get(ctx context.Context) (View, error) {
	if s.Account == nil {
		return View{}, nil
	}
	standing, err := s.Account.Current(ctx)
	view := View{SignedIn: s.Account.SignedIn(ctx)}
	if err != nil {
		// A broken or stale record is not proof that this person needs
		// to pay again. Leave both the invitation and checkout links out.
		slog.WarnContext(ctx, "supporter record not usable", "error", err)
		return view, nil
	}
	view.Support = standing
	if standing.Supporter || (view.SignedIn && standing.CheckedAt.IsZero()) {
		return view, nil
	}
	view.Amounts = s.currentAmounts(ctx)
	if len(view.Amounts) == 0 {
		return view, nil
	}
	kept, err := s.invitation(ctx)
	if err != nil {
		// A failure to read an opt-out must never invite the person.
		slog.WarnContext(ctx, "support invitations unavailable", "error", err)
		return view, nil
	}
	view.MayInvite = s.mayInvite(ctx, view, kept)
	return view, nil
}

// Refresh asks the website again, then answers.
func (s *Service) Refresh(ctx context.Context) (View, error) {
	if s.Account != nil {
		if _, err := s.Account.Refresh(ctx); err != nil {
			return View{}, fmt.Errorf("%w: %v", ErrUnreachable, err)
		}
		s.mu.Lock()
		s.amountsTil = time.Time{}
		s.mu.Unlock()
	}
	return s.Get(ctx)
}

// ErrUnreachable means the website could not be asked. The kept answer stands.
var ErrUnreachable = errors.New("vrooli.com could not be asked. Try again later")

// SetInvitation keeps the answer to the balloon. "Not again" is never undone.
func (s *Service) SetInvitation(ctx context.Context, seen, never bool) (View, error) {
	if err := s.keep(ctx, seen, never); err != nil {
		return View{}, err
	}
	return s.Get(ctx)
}

func (s *Service) mayInvite(ctx context.Context, view View, kept invitation) bool {
	if view.Support.Supporter || kept.Never || len(view.Amounts) == 0 {
		return false
	}
	if !kept.LastSeen.IsZero() && s.Now().Sub(kept.LastSeen) < invitationGap {
		return false
	}
	if s.NeedsPerson == nil {
		return false
	}
	needs, err := s.NeedsPerson(ctx)
	return err == nil && !needs
}

func (s *Service) currentAmounts(ctx context.Context) []monetization.SupportAmount {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Now().Before(s.amountsTil) {
		return s.amounts
	}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	amounts, err := s.Account.Amounts(ctx)
	if err != nil {
		s.amounts, s.amountsTil = nil, s.Now().Add(amountsRetry)
		return nil
	}
	s.amounts, s.amountsTil = amounts, s.Now().Add(amountsAge)
	return amounts
}

func (s *Service) invitation(ctx context.Context) (invitation, error) {
	_, kept, err := s.read(ctx)
	return kept, err
}

func (s *Service) keep(ctx context.Context, seen, never bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, kept, err := s.read(ctx)
	if err != nil {
		return err
	}
	if seen {
		kept.LastSeen = s.Now().UTC()
	}
	kept.Never = kept.Never || never
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("keep the answer: %w", err)
	}
	if err := storage.WriteFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("keep the answer: %w", err)
	}
	return nil
}

func (s *Service) read(ctx context.Context) (string, invitation, error) {
	dir, err := s.Dir(ctx)
	if err != nil {
		return "", invitation{}, fmt.Errorf("find the support file: %w", err)
	}
	path := filepath.Join(dir, fileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, invitation{}, nil
	}
	if err != nil {
		return "", invitation{}, fmt.Errorf("read the support file: %w", err)
	}
	var kept invitation
	if json.Unmarshal(data, &kept) != nil {
		// A damaged file may have held "not again": do not ask.
		kept = invitation{Never: true}
	}
	return path, kept, nil
}
