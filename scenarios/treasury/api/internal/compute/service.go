// Package compute counts what each agent may spend on rented computers. It
// records an amount another app reports and never pays anything.
package compute

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"treasury/internal/budget"

	"github.com/vrooli/api-core/schedule"
)

var (
	ErrInvalid  = errors.New("invalid compute spend")
	ErrNotFound = errors.New("compute spend not found")
)

// Refusal is a plain no, said to the agent.
type Refusal struct{ Reason string }

func (r *Refusal) Error() string { return r.Reason }

type Status string

const (
	Approved Status = "approved"
	Pending  Status = "pending"
	Declined Status = "declined"
	Expired  Status = "expired"
)

const (
	week = 7 * 24 * time.Hour
	// AnswerWindow is how long a person has to answer.
	AnswerWindow = 24 * time.Hour
	// openAsks is how many unanswered asks one agent may have.
	openAsks = 3
)

type Allowance struct {
	Profile                               string
	Enabled                               bool
	WeeklyMinor, AskAboveMinor, UsedMinor int64
	Currency                              string
}

type Spend struct {
	ID, Profile, RunID, Currency, Provider string
	ReviewDigest, Summary, Resolver        string
	Reason                                 string
	AmountMinor                            int64
	Status                                 Status
	CreatedAt, ExpiresAt                   time.Time
}

// Agent is what Agent Manager vouches for. Its profile is who it is, as
// provenance.AgentProfile reads it: a new run keeps it, and a profile nobody
// chose has no allowance.
type Agent struct{ Profile, RunID string }

// Freezes is Treasury's stop switch.
type Freezes interface {
	ScenarioFreezeStatus(context.Context) (budget.FreezeControl, error)
}

// Asker puts a pending spend in front of the person.
type Asker interface {
	Raise(context.Context, Spend, Allowance) error
}

type Service struct {
	db      DB
	clock   schedule.Clock
	freezes Freezes
	asker   Asker
	costs   Costs
	mu      sync.Mutex
	// presses counts, per review digest, the spends asked or approved since
	// this process started. It is read and written under mu.
	presses map[string]uint64
}

func NewService(db DB, clock schedule.Clock, freezes Freezes) *Service {
	return &Service{db: db, clock: clock, freezes: freezes, presses: map[string]uint64{}}
}

func (s *Service) WithAsker(asker Asker) *Service {
	s.asker = asker
	return s
}

const (
	frozen = "Treasury is frozen, so agents cannot spend."
	over   = "What was reviewed is already settled. Review the change again."
)

func (s *Service) stopped(ctx context.Context) (bool, error) {
	control, err := s.freezes.ScenarioFreezeStatus(ctx)
	return control.Frozen, err
}

// Own is the allowance of the agent that asks.
func (s *Service) Own(ctx context.Context, agent Agent) (Allowance, error) {
	if agent.Profile != "" {
		s.learnCosts(ctx, agent.Profile)
	}
	return s.own(ctx, agent)
}

func (s *Service) own(ctx context.Context, agent Agent) (Allowance, error) {
	if agent.Profile == "" {
		return Allowance{}, &Refusal{"This agent has no launch profile, so it cannot spend."}
	}
	return s.allowance(ctx, agent.Profile)
}

// Propose counts an agent's spend, or holds it for the person. The same id is
// the same spend. Without an allowance the person is asked about this one.
func (s *Service) Propose(ctx context.Context, agent Agent, in Spend) (Spend, error) {
	in.ID, in.Currency, in.Provider = strings.TrimSpace(in.ID), strings.ToUpper(strings.TrimSpace(in.Currency)), strings.TrimSpace(in.Provider)
	if in.ID == "" || len(in.ID) > 200 || in.AmountMinor <= 0 || len(in.Currency) != 3 || in.Provider == "" || in.ReviewDigest == "" || len(in.Summary) > 300 {
		return Spend{}, fmt.Errorf("%w: an id, an amount, its currency, a provider and a review digest are required", ErrInvalid)
	}
	if agent.Profile != "" {
		s.learnCosts(ctx, agent.Profile)
	}
	spend, allowance, asked, err := s.record(ctx, agent, in)
	if err == nil && asked && s.asker != nil {
		// The record is what counts. A notice that fails is sent again later.
		if err := s.asker.Raise(ctx, spend, allowance); err != nil {
			slog.Warn("compute spend notice was not sent", "spend", spend.ID, "error", err)
		}
	}
	return spend, err
}

func (s *Service) record(ctx context.Context, agent Agent, in Spend) (Spend, Allowance, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	allowance, err := s.own(ctx, agent)
	if err != nil {
		return Spend{}, allowance, false, err
	}
	s.presses[in.ReviewDigest]++
	if done, err := s.settled(ctx, in.ReviewDigest); err != nil || done {
		if err == nil {
			err = &Refusal{over}
		}
		return Spend{}, allowance, false, err
	}
	switch had, err := s.spend(ctx, in.ID); {
	case err == nil:
		if had.Profile != agent.Profile || had.AmountMinor != in.AmountMinor || had.Currency != in.Currency || had.Provider != in.Provider || had.ReviewDigest != in.ReviewDigest {
			return Spend{}, allowance, false, fmt.Errorf("%w: this id was used for a different spend", ErrInvalid)
		}
		return had, allowance, false, nil
	case !errors.Is(err, ErrNotFound):
		return Spend{}, allowance, false, err
	}
	if stopped, err := s.stopped(ctx); err != nil || stopped {
		if err == nil {
			err = &Refusal{frozen}
		}
		return Spend{}, allowance, false, err
	}
	now := s.clock.Now().UTC()
	in.Profile, in.RunID, in.Status, in.Resolver = agent.Profile, agent.RunID, Approved, ""
	in.CreatedAt, in.ExpiresAt = now, now.Add(AnswerWindow)
	switch {
	case !allowance.Enabled:
		in.Status, in.Reason = Pending, "A person has not allowed this agent to spend. They have been asked about this one."
	case in.Currency != allowance.Currency:
		return Spend{}, allowance, false, &Refusal{"Its allowance is in " + allowance.Currency + "."}
	case in.AmountMinor > allowance.WeeklyMinor-allowance.UsedMinor:
		return Spend{}, allowance, false, &Refusal{"It goes over what this agent may spend in a week."}
	case in.AmountMinor > allowance.AskAboveMinor:
		in.Status, in.Reason = Pending, "It costs more than this agent may spend without asking."
	}
	if in.Status == Pending {
		var open int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM compute_spends WHERE agent_profile=? AND status='pending' AND expires_at>?`, agent.Profile, now.Unix()).Scan(&open); err != nil {
			return Spend{}, allowance, false, err
		}
		if open >= openAsks {
			return Spend{}, allowance, false, &Refusal{"This agent already has asks waiting for an answer."}
		}
	}
	if err := s.insert(ctx, in); err != nil {
		return Spend{}, allowance, false, err
	}
	return in, allowance, in.Status == Pending, nil
}

// Get reads one of the asking agent's own spends.
func (s *Service) Get(ctx context.Context, agent Agent, id string) (Spend, error) {
	spend, err := s.spend(ctx, strings.TrimSpace(id))
	if err == nil && spend.Profile != agent.Profile {
		return Spend{}, ErrNotFound
	}
	return spend, err
}

// Resolve is the person's answer. It never lifts the week.
func (s *Service) Resolve(ctx context.Context, id string, approve bool, resolver string) (Spend, error) {
	if approve {
		s.learnCosts(ctx, "")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	spend, err := s.spend(ctx, strings.TrimSpace(id))
	if err != nil {
		return Spend{}, err
	}
	want := Declined
	if approve {
		want = Approved
	}
	if strings.TrimSpace(resolver) == "" {
		return Spend{}, fmt.Errorf("%w: who answers is required", ErrInvalid)
	}
	if spend.Status != Pending {
		if spend.Status == want {
			return spend, nil
		}
		return Spend{}, &Refusal{"This ask was already " + string(spend.Status) + "."}
	}
	if approve {
		s.presses[spend.ReviewDigest]++
		if done, err := s.settled(ctx, spend.ReviewDigest); err != nil || done {
			if err == nil {
				err = &Refusal{over}
			}
			return Spend{}, err
		}
		if stopped, err := s.stopped(ctx); err != nil || stopped {
			if err == nil {
				err = &Refusal{frozen}
			}
			return Spend{}, err
		}
		allowance, err := s.allowance(ctx, spend.Profile)
		if err != nil {
			return Spend{}, err
		}
		if allowance.Enabled && spend.AmountMinor > allowance.WeeklyMinor-allowance.UsedMinor {
			return Spend{}, &Refusal{"It goes over what this agent may spend in a week."}
		}
	}
	if err := s.settle(ctx, spend.ID, want, resolver); err != nil {
		return Spend{}, err
	}
	return s.spend(ctx, spend.ID)
}

// Set is the person's choice for one agent.
func (s *Service) Set(ctx context.Context, a Allowance, by string) (Allowance, error) {
	a.Profile, a.Currency = strings.TrimSpace(a.Profile), strings.ToUpper(strings.TrimSpace(a.Currency))
	if a.Profile == "" || len(a.Profile) > 200 || len(a.Currency) != 3 || a.WeeklyMinor < 0 || a.AskAboveMinor < 0 || a.AskAboveMinor > a.WeeklyMinor || strings.TrimSpace(by) == "" {
		return Allowance{}, fmt.Errorf("%w: an agent, a currency, and an ask-above within the week are required", ErrInvalid)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO compute_allowances(agent_profile,enabled,weekly_minor,ask_above_minor,currency,set_by,updated_at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(agent_profile) DO UPDATE SET enabled=excluded.enabled,weekly_minor=excluded.weekly_minor,ask_above_minor=excluded.ask_above_minor,currency=excluded.currency,set_by=excluded.set_by,updated_at=excluded.updated_at`,
		a.Profile, a.Enabled, a.WeeklyMinor, a.AskAboveMinor, a.Currency, by, s.clock.Now().Unix()); err != nil {
		return Allowance{}, err
	}
	return s.allowance(ctx, a.Profile)
}

// List is every agent a person chose something for, and every one that asked.
func (s *Service) List(ctx context.Context) ([]Allowance, error) {
	s.learnCosts(ctx, "")
	profiles, err := s.strings(ctx, `SELECT agent_profile FROM compute_allowances UNION SELECT agent_profile FROM compute_spends ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	out := make([]Allowance, 0, len(profiles))
	for _, profile := range profiles {
		a, err := s.allowance(ctx, profile)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// Waiting lists the asks nobody answered yet.
func (s *Service) Waiting(ctx context.Context) ([]Spend, error) {
	ids, err := s.strings(ctx, `SELECT id FROM compute_spends WHERE status='pending' AND expires_at>? ORDER BY created_at`, s.clock.Now().Unix())
	if err != nil {
		return nil, err
	}
	out := make([]Spend, 0, len(ids))
	for _, id := range ids {
		spend, err := s.spend(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, spend)
	}
	return out, nil
}
