package computers

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	operatorinputsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs"
	operatorinputsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs/operatorinputsv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

// Questions are the open ones of that computer.
func (t There) Questions(ctx context.Context) ([]library.Question, error) {
	answer := &operatorinputsv1.ListOperatorInputsResponse{}
	if err := t.ask(ctx, operatorinputsconnect.OperatorInputsServiceListOperatorInputsProcedure, &operatorinputsv1.ListOperatorInputsRequest{}, answer); err != nil {
		return nil, err
	}
	var open []library.Question
	for _, one := range answer.GetRequests() {
		if one.GetDecision() != operatorcapability.DecisionDeclined {
			open = append(open, library.Question{Title: one.GetTitle(), Detail: one.GetDescription()})
		}
	}
	return open, nil
}

// Asking are the computers whose questions can be answered from here, as they said
// when the list of computers was last made.
func (s *Service) Asking() []library.Asking {
	s.askingMu.Lock()
	defer s.askingMu.Unlock()
	return slices.Clone(s.asking)
}

// hearQuestions asks every computer that is awake and may be changed from here. One
// that does not answer now still asks what it asked before.
func (s *Service) hearQuestions(ctx context.Context, joined []Joined) {
	if s.Questions == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, listPatience)
	defer cancel()
	before := map[string][]library.Question{}
	for _, one := range s.Asking() {
		before[one.Target] = one.Questions
	}
	heard := make([]library.Asking, len(joined))
	var asking sync.WaitGroup
	seats := make(chan struct{}, askTogether)
	for index, one := range joined {
		if !one.Online || !one.MayAsk || one.Level != computersv1.Level_LEVEL_ANYTHING {
			continue
		}
		asking.Go(func() {
			heard[index] = library.Asking{Target: one.ID, Name: one.Name, Questions: before[one.ID]}
			select {
			case seats <- struct{}{}:
				defer func() { <-seats }()
			case <-ctx.Done():
				return
			}
			open, err := s.Questions(ctx, one.ID)
			if err != nil && (IsKind(err, Silent) || ctx.Err() != nil) {
				return
			}
			if err != nil && !IsKind(err, NotPossible) { // One that is too old asks nothing.
				slog.Warn("the questions of a computer are not known", "computer", one.ID, "error", err)
			}
			heard[index].Questions = open
		})
	}
	asking.Wait()
	s.askingMu.Lock()
	defer s.askingMu.Unlock()
	s.asking = slices.DeleteFunc(heard, func(one library.Asking) bool { return len(one.Questions) == 0 })
}
