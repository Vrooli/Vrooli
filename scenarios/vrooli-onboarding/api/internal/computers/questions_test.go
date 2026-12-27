package computers

import (
	"context"
	"testing"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/setup/v1"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	operatorinputsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/proto"
)

// Only a computer whose questions can be answered from here is asked for them.
func TestQuestionsOfComputersThatCanBeAnsweredFromHere(t *testing.T) {
	const all, look = computersv1.Level_LEVEL_ANYTHING, computersv1.Level_LEVEL_LOOK_ONLY
	asleep := awake("asleep", "Asleep", all)
	asleep.Online = false
	s := newStreet(awake("attic", "Attic", all), awake("quiet", "Quiet", all), asleep, awake("limited", "Limited", look))
	service := s.service(t, t.TempDir())
	open, failed := []library.Question{{Title: "Open the keys"}}, error(nil)
	service.Questions = func(_ context.Context, target string) ([]library.Question, error) {
		if target == "attic" {
			return open, failed
		}
		if target != "quiet" {
			t.Errorf("%s was asked", target)
		}
		return nil, nil
	}
	asks := func(step string, want int) {
		t.Helper()
		list(t, service)
		got := service.Asking()
		if len(got) != want || want == 1 && (got[0].Target != "attic" || got[0].Name != "Attic" || len(got[0].Questions) != 1) {
			t.Errorf("%s: %+v", step, got)
		}
	}
	asks("a question", 1)
	open, failed = nil, no(Silent, "It does not answer.")
	asks("it says nothing for a moment", 1)
	failed = nil
	asks("it was answered", 0)
}

func TestADeclinedQuestionIsNotOpen(t *testing.T) {
	there := There{Target: "attic", Ask: func(_ context.Context, _, _ string, _, answer proto.Message) error {
		proto.Merge(answer, &operatorinputsv1.ListOperatorInputsResponse{Requests: []*setupv1.OperatorInputRequest{
			{Id: "a", Title: "Open the keys", Description: "They are locked."}, {Id: "b", Title: "No thanks", Decision: "declined"},
		}})
		return nil
	}}
	if open, err := there.Questions(t.Context()); err != nil || len(open) != 1 || open[0] != (library.Question{Title: "Open the keys", Detail: "They are locked."}) {
		t.Errorf("open = %v, %v", open, err)
	}
}
