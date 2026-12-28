// Package access asks a computer that limits itself for more. Only a person there
// lifts that limit, never this side: it sends the question and hears the answer.
package access

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/internal/pairing"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"
)

type State string

const (
	Waiting State = "waiting"
	Allowed State = "allowed"
	Refused State = "refused"
	Expired State = "expired"
)

const (
	// goodFor is how long a question waits for an answer.
	goodFor = 7 * 24 * time.Hour
	// afterNo is how long a no stands before the same may be asked again.
	afterNo = 24 * time.Hour
	// sendEvery is how often a question goes out until the other side has it.
	sendEvery  = time.Minute
	lookEvery  = 15 * time.Second
	mostReason = 280
	mostName   = 160
)

// Ask is one question and what became of it.
type Ask struct {
	ID         string    `json:"id"`
	NodeID     string    `json:"node_id"`
	Level      string    `json:"level"`
	Reason     string    `json:"reason"`
	AskedBy    string    `json:"asked_by"`
	State      State     `json:"state"`
	AskedAt    time.Time `json:"asked_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	AnsweredBy string    `json:"answered_by,omitempty"`
	AnsweredAt time.Time `json:"answered_at,omitzero"`
	Delivered  bool      `json:"delivered,omitempty"`
}

// Answer is what the agent of the other computer brings back. Without a time it
// says only that the question arrived.
type Answer struct {
	AskID, NodeID string
	Allowed       bool
	By            string
	At            time.Time
}

var ErrNotFound = errors.New("there is no such question")

// Refusal is why nothing is asked. Its text is for a person.
type Refusal string

func (r Refusal) Error() string { return string(r) }

// ErrInvalid is a question that cannot be shown to anybody.
type ErrInvalid string

func (e ErrInvalid) Error() string { return string(e) }

// Nodes are the computers that joined.
type Nodes interface {
	Get(context.Context, string) (registry.Node, error)
}

type Config struct {
	Store *Store
	Nodes Nodes
	// Health is what a computer says of itself, also of its own limit.
	Health func(nodeID string) (presence.HealthSnapshot, bool)
	// Send pushes a question to a computer, and answers whether one listened.
	Send   func(ctx context.Context, ask Ask) (bool, error)
	Logger *log.Logger
	Now    func() time.Time
}

type Service struct {
	Config
	sent map[string]time.Time
	poke chan struct{}
}

func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = log.Default()
	}
	return &Service{Config: cfg, sent: map[string]time.Time{}, poke: make(chan struct{}, 1)}
}

// AskForMore asks once. While a question for this computer and level is open, it
// answers that one.
func (s *Service) AskForMore(ctx context.Context, nodeID, level, reason, askedBy string) (Ask, error) {
	reason, askedBy = plain(reason, mostReason), plain(askedBy, mostName)
	switch {
	case level != nodestate.LevelOperate && level != nodestate.LevelFull:
		return Ask{}, ErrInvalid(fmt.Sprintf("level: %q is not one of %s and %s", level, nodestate.LevelOperate, nodestate.LevelFull))
	case reason == "":
		return Ask{}, ErrInvalid("reason: say in plain words what it is for")
	case askedBy == "":
		return Ask{}, ErrInvalid("asked_by: say who asks")
	}
	node, err := s.Nodes.Get(ctx, nodeID)
	if err != nil {
		return Ask{}, err
	}
	if node.Revoked() || node.Kind != "" && node.Kind != registry.KindAgent {
		return Ask{}, Refusal("This computer cannot be asked. It has to be joined first.")
	}
	if err := s.limited(node, level); err != nil {
		return Ask{}, err
	}
	now := s.Now().UTC()
	last, err := s.Store.last(ctx, node.ID, level)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return Ask{}, err
	case last.State == Waiting && last.overdue(now):
		if err := s.end(ctx, last); err != nil {
			return Ask{}, err
		}
	case last.State == Refused && now.Before(last.AnsweredAt.Add(afterNo)):
		return Ask{}, Refusal("Somebody at that computer said no to this. Ask again a day later.")
	}
	ask, err := s.Store.open(ctx, Ask{ID: uuid.NewString(), NodeID: node.ID, Level: level, Reason: reason, AskedBy: askedBy, State: Waiting, AskedAt: now, ExpiresAt: now.Add(goodFor)})
	if err == nil {
		select {
		case s.poke <- struct{}{}:
		default:
		}
	}
	return ask, err
}

// limited answers nil only when a person at that computer has to lift its limit.
func (s *Service) limited(node registry.Node, level string) error {
	health, known := s.Health(node.ID)
	switch {
	case !known:
		return Refusal("This computer is off. Ask when it is on again.")
	case health.OwnLimit == "" && health.ReadingsOnly:
		return Refusal("Vrooli on that computer is too old for this. Update it there first.")
	case health.OwnLimit != "" && slices.Index(nodestate.Levels(), health.OwnLimit) < slices.Index(nodestate.Levels(), level):
		return nil
	case !pairing.Holds(node.Scopes, pairing.Preset(level)):
		return Refusal("The limit of that computer is set here, so it is lifted here. Nobody there has to answer.")
	}
	return Refusal("That computer allows this already.")
}

func (s *Service) Get(ctx context.Context, id string) (Ask, error) { return s.Store.get(ctx, id) }

// List answers the questions to one computer, or to all.
func (s *Service) List(ctx context.Context, nodeID string) ([]Ask, error) {
	if nodeID == "" {
		return s.Store.list(ctx, "")
	}
	return s.Store.list(ctx, "WHERE node_id = ?", nodeID)
}

// Answered takes an answer. The caller has checked that this node sends it. The
// same one may come again.
func (s *Service) Answered(ctx context.Context, answer Answer) error {
	ask, err := s.Store.get(ctx, answer.AskID)
	if err != nil {
		return err
	}
	if ask.NodeID != answer.NodeID {
		return ErrNotFound
	}
	if answer.At.IsZero() {
		if ask.Delivered || ask.State != Waiting {
			return nil
		}
		ask.Delivered = true
		return s.Store.save(ctx, ask)
	}
	// A yes that was given in time counts, also when it comes late.
	if (ask.State != Waiting && ask.State != Expired) || ask.overdue(answer.At) {
		return nil
	}
	ask.Delivered, ask.AnsweredBy, ask.AnsweredAt, ask.State = true, plain(answer.By, mostName), answer.At.UTC(), Refused
	if answer.Allowed {
		ask.State = Allowed
	}
	return s.Store.settle(ctx, ask)
}

// Run sends what is open until it arrived, and ends what nobody answered.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		if err := s.look(ctx); err != nil && ctx.Err() == nil {
			s.Logger.Printf("access: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.poke:
		}
	}
}

func (s *Service) look(ctx context.Context) error {
	asks, err := s.Store.list(ctx, "WHERE open = 1")
	if err != nil {
		return err
	}
	var failures []error
	open := map[string]time.Time{}
	now := s.Now()
	for _, ask := range asks {
		if ask.overdue(now) {
			failures = append(failures, s.end(ctx, ask))
			continue
		}
		open[ask.ID] = s.sent[ask.ID]
		if ask.Delivered || now.Sub(open[ask.ID]) < sendEvery {
			continue
		}
		heard, err := s.Send(ctx, ask)
		if heard {
			open[ask.ID] = now
		}
		failures = append(failures, err)
	}
	s.sent = open
	return errors.Join(failures...)
}

func (s *Service) end(ctx context.Context, ask Ask) error {
	ask.State = Expired
	return s.Store.save(ctx, ask)
}

// plain keeps words on one line and to a length.
func plain(text string, most int) string {
	kept := []rune(strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }), " "))
	return string(kept[:min(len(kept), most)])
}
