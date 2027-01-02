package operatorcapability

import (
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"testing"
)

func useQueue(t *testing.T, requests ...Request) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "operator-input.json")
	old := queuePathFn
	queuePathFn = func() (string, error) { return path, nil }
	t.Cleanup(func() { queuePathFn = old })
	if err := Replace(requests); err != nil {
		t.Fatal(err)
	}
}

func queued(t *testing.T) []Request {
	t.Helper()
	queue, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return queue.Requests
}

func threeQuestions() (secret, choice, approval Request) {
	return Request{ID: "store:passphrase", Kind: KindSecret, Title: "Passphrase", Required: true},
		Request{ID: "profile", Kind: KindChoice, Title: "Profile", Options: []string{"starter", "custom"}, Required: true},
		Request{ID: "journal:approve", Kind: KindBoolean, Title: "Approve", Default: "false", Declinable: true}
}

func TestOneAnswerLeavesEveryOtherQuestionAsItWas(t *testing.T) {
	secret, choice, approval := threeQuestions()
	useQueue(t, secret, choice, approval)
	var applied map[string]string
	if _, err := ResolveWith([]Answer{{RequestID: secret.ID, Value: "words"}}, func(values map[string]string) error {
		applied = maps.Clone(values)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{secret.ID: "words"}; !maps.Equal(applied, want) {
		t.Errorf("applied %v, want only the given answer", applied)
	}
	if got := queued(t); !reflect.DeepEqual(got, []Request{choice, approval}) {
		t.Errorf("still open: %+v", got)
	}
	if err := Resolve(nil); err != nil || len(queued(t)) != 2 {
		t.Errorf("no answer changed the questions: %v", err)
	}
}

func TestAnAnswerThatIsNotTakenLeavesAllQuestions(t *testing.T) {
	secret, choice, approval := threeQuestions()
	for name, tc := range map[string]struct {
		answers []Answer
		apply   error
	}{
		"empty":        {answers: []Answer{{RequestID: secret.ID}}},
		"wrong choice": {answers: []Answer{{RequestID: choice.ID, Value: "other"}}},
		"unknown":      {answers: []Answer{{RequestID: "gone", Value: "x"}}},
		"twice":        {answers: []Answer{{RequestID: choice.ID, Value: "starter"}, {RequestID: choice.ID, Value: "custom"}}},
		"can't refuse": {answers: []Answer{{RequestID: secret.ID, Declined: true}}},
		"not applied":  {answers: []Answer{{RequestID: secret.ID, Value: "words"}}, apply: errors.New("no")},
	} {
		useQueue(t, secret, choice, approval)
		if _, err := ResolveWith(tc.answers, func(map[string]string) error {
			if tc.apply == nil {
				t.Errorf("%s: applied", name)
			}
			return tc.apply
		}); err == nil {
			t.Errorf("%s: taken", name)
		}
		if got := queued(t); !reflect.DeepEqual(got, []Request{secret, choice, approval}) {
			t.Errorf("%s: still open: %+v", name, got)
		}
	}
}

func TestWhatApplyingAsksOrWithdrawsStays(t *testing.T) {
	secret, choice, approval := threeQuestions()
	useQueue(t, secret, approval)
	if _, err := ResolveWith([]Answer{{RequestID: approval.ID, Value: "true"}}, func(map[string]string) error {
		return Replace([]Request{choice, approval})
	}); err != nil {
		t.Fatal(err)
	}
	if got := queued(t); !reflect.DeepEqual(got, []Request{choice}) {
		t.Errorf("still open: %+v", got)
	}
}

func TestRemoveCapabilityReconcilesMetadataWithoutAnswers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "operator-input.json")
	old := queuePathFn
	queuePathFn = func() (string, error) { return path, nil }
	t.Cleanup(func() { queuePathFn = old })
	if err := Replace([]Request{
		{ID: "demo:sink", CapabilityID: "demo", InputID: "sink", Kind: KindPath, Title: "Destination", Required: true},
		{ID: "other:choice", CapabilityID: "other", InputID: "choice", Kind: KindChoice, Title: "Choice", Options: []string{"a"}, Required: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := RemoveCapability("demo"); err != nil {
		t.Fatal(err)
	}
	queue, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(queue.Requests) != 1 || queue.Requests[0].CapabilityID != "other" {
		t.Fatalf("remaining queue = %#v", queue.Requests)
	}
}
