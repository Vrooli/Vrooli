package setup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

// readTimeout is how long one rule may take to say how it is. A slow app costs
// its own rule and nothing else.
const readTimeout = 4 * time.Second

// ErrAbsent says that nothing on this computer follows the rule.
var ErrAbsent = errors.New("nothing here follows this rule")

// Answer is one thing a person can choose.
type Answer struct {
	Value, Label, Detail string
	// Said replaces the label in a list of changes, when they differ.
	Said string
	// Blocked says why this cannot be chosen now.
	Blocked string
}

// State is how a rule is now.
type State struct {
	Value, Label string
	// Answers is empty for a rule that is only read here.
	Answers []Answer
	// Href is where the setting is changed, when another app keeps it.
	Href string
}

// Provider reads one rule from whatever really follows it.
type Provider interface {
	Read(ctx context.Context) (State, error)
}

// Setter is a Provider whose rule can be changed from here.
type Setter interface {
	Provider
	Set(ctx context.Context, value string) error
}

// Rules is every rule this computer may have, by id.
type Rules map[string]Provider

type reading struct {
	words Words
	state State
}

func (r reading) changeable() bool { return len(r.state.Answers) > 0 }

// read asks every rule at once and keeps the ones that answered, in the order of
// the data. A rule that did not answer is kept when the data has words for that:
// it then has no value, and nothing to choose.
func (r Rules) read(ctx context.Context) []reading {
	found := make([]*reading, len(data.Rules))
	var wait sync.WaitGroup
	for index, words := range data.Rules {
		if r[words.ID] == nil {
			continue
		}
		wait.Go(func() {
			state, err := r.readOne(ctx, words.ID)
			if err != nil {
				// Some rules matter too much to vanish without a word.
				unknown := words.Labels["unknown"]
				if unknown == "" || errors.Is(err, ErrAbsent) {
					return
				}
				state = State{Label: unknown}
			}
			found[index] = &reading{words: words, state: state}
		})
	}
	wait.Wait()
	var all []reading
	for _, one := range found {
		if one != nil {
			all = append(all, *one)
		}
	}
	return all
}

func (r Rules) readOne(ctx context.Context, id string) (State, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	type answer struct {
		state State
		err   error
	}
	// An owner that ignores the deadline must not hold the page.
	done := make(chan answer, 1)
	go func() {
		// A request that breaks costs its own answer. So does a rule, although it
		// is read next to the request.
		defer func() {
			if broken := recover(); broken != nil {
				slog.Default().Error("reading a house rule broke", "rule", id, "error", broken, "stack", string(debug.Stack()))
				done <- answer{err: fmt.Errorf("reading %q broke", id)}
			}
		}()
		state, err := r[id].Read(ctx)
		done <- answer{state, err}
	}()
	select {
	case got := <-done:
		return got.state, got.err
	case <-ctx.Done():
		return State{}, ctx.Err()
	}
}

// Plan says what one answer would change. It changes nothing.
func (r Rules) Plan(ctx context.Context, id, value string) (library.RuleChange, error) {
	provider := r[id]
	index := slices.IndexFunc(data.Rules, func(words Words) bool { return words.ID == id })
	if provider == nil || index < 0 {
		return library.RuleChange{Blocked: fmt.Sprintf("There is no rule called %q here.", id)}, nil
	}
	words := data.Rules[index]
	state, err := r.readOne(ctx, id)
	if err != nil {
		return library.RuleChange{Name: words.Name, Blocked: fmt.Sprintf("We cannot change %q now, because it does not say how it is.", words.Name)}, nil
	}
	_, setter := provider.(Setter)
	if !setter || len(state.Answers) == 0 {
		return library.RuleChange{Name: words.Name, Blocked: fmt.Sprintf("%q cannot be changed here.", words.Name)}, nil
	}
	if value == state.Value {
		return library.RuleChange{Name: words.Name}, nil // It is like that already.
	}
	chosen := slices.IndexFunc(state.Answers, func(answer Answer) bool { return answer.Value == value })
	if chosen < 0 {
		return library.RuleChange{Name: words.Name, Blocked: fmt.Sprintf("%q is not an answer to %q", value, words.Question)}, nil
	}
	answer := state.Answers[chosen]
	if answer.Blocked != "" {
		return library.RuleChange{Name: words.Name, Blocked: answer.Blocked}, nil
	}
	if planner, ok := provider.(interface {
		PlanChange(ctx context.Context, value string) (sentence, before, applyValue, blocked string, err error)
	}); ok {
		sentence, before, applyValue, blocked, err := planner.PlanChange(ctx, value)
		if err != nil {
			return library.RuleChange{Name: words.Name}, err
		}
		if blocked != "" {
			return library.RuleChange{Name: words.Name, Blocked: blocked}, nil
		}
		if sentence == "" {
			return library.RuleChange{Name: words.Name}, nil
		}
		return library.RuleChange{Name: words.Name, Sentence: sentence, Before: before, ApplyValue: applyValue}, nil
	}
	said := answer.Said
	if said == "" {
		said = answer.Label
	}
	return library.RuleChange{Name: words.Name, Sentence: fill(words.Said, "choice", said), Before: state.Value}, nil
}

// Set makes one answer so.
func (r Rules) Set(ctx context.Context, id, value string) error {
	setter, ok := r[id].(Setter)
	if !ok {
		return fmt.Errorf("there is no rule called %q that can be changed here", id)
	}
	return setter.Set(ctx, value)
}

func (r reading) wire() *setupv1.Rule {
	rule := &setupv1.Rule{Id: r.words.ID, Question: r.words.Question, Value: r.state.Value, Label: r.state.Label, Href: r.state.Href, FirstDay: r.words.FirstDay}
	for _, answer := range r.state.Answers {
		detail := answer.Detail
		if answer.Blocked != "" {
			detail = answer.Blocked
		}
		rule.Choices = append(rule.Choices, &setupv1.Choice{Value: answer.Value, Label: answer.Label, Detail: detail, Available: answer.Blocked == ""})
	}
	return rule
}
