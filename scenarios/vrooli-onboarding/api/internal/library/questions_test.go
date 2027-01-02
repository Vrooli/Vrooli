package library

import (
	"errors"
	"testing"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

// Home says it while a question is open, first of all, and leads to the page of the
// computer that asks. The page that waits for news hears of it.
func TestAnOpenQuestionStandsOnHome(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	w.runs("demo", operatorstate.ModeAlwaysOn, controlplane.StateTrouble)
	quiet := w.look()
	keys := Question{Title: "Start with no saved keys", Detail: "The locked ones are kept"}
	open, failed := []Question{keys}, error(nil)
	w.library.Questions = func() ([]Question, error) { return open, failed }
	w.library.Elsewhere = func() []Asking {
		return []Asking{{Target: "node 7", Name: "Attic", Questions: []Question{keys, {Title: "Where copies go"}}}}
	}

	now := w.look()
	if len(now.attention) != 3 || now.revision == quiet.revision {
		t.Fatalf("attention = %v", now.attention)
	}
	mine, theirs := now.attention[0], now.attention[2]
	if mine.Id != "questions" || mine.Title != "Vrooli has a question for you" || mine.Detail != "Start with no saved keys. The locked ones are kept." || mine.Actions[0].GetHref() != "/computer" {
		t.Errorf("mine = %v", mine)
	}
	if theirs.Id != "questions:node 7" || theirs.Title != "Attic has 2 questions for you" || theirs.Detail != "Start with no saved keys and Where copies go." || theirs.Actions[0].GetHref() != "/computers/node%207" {
		t.Errorf("theirs = %v", theirs)
	}

	open, w.library.Elsewhere = nil, nil
	if now := w.look(); len(now.attention) != 1 || now.revision != quiet.revision {
		t.Errorf("after the answer = %v", now.attention)
	}
	failed = errors.New("the list cannot be read")
	if now := w.look(); len(now.attention) != 1 {
		t.Errorf("a list that cannot be read costs more than itself: %v", now.attention)
	}
}
