package scenariohandlers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
)

// doer notes what it was asked to do.
type doer struct {
	appinstall.Operator
	harmless bool
	done     []appinstall.Wish
}

func (d *doer) Plan(_ context.Context, wish appinstall.Wish) (appinstall.Plan, error) {
	return appinstall.Plan{Wish: wish, Digest: "abc", NeedsPerson: !d.harmless, Sentences: []string{"This is what happens."}}, nil
}

func (d *doer) Apply(_ context.Context, wish appinstall.Wish, _ string, _ func(appinstall.Progress)) (appinstall.Outcome, error) {
	d.done = append(d.done, wish)
	return appinstall.Outcome{App: wish.App, Sentence: "Done."}, nil
}

func change(t *testing.T, apps *doer, wish appinstall.Wish, request scenariocli.AppChangeRequest) (*doer, string, error) {
	t.Helper()
	id := scenariocli.CommandRemove
	for command, action := range scenariocli.AppChangeCommands {
		if action == wish.Action {
			id = command
		}
	}
	out := &bytes.Buffer{}
	wish.App = "tide-notes"
	request.Wish = wish
	deps := rootcli.HandlerDeps[struct{}]{Stdout: func(struct{}) io.Writer { return out }}
	err := changeApp(deps, struct{}{}, id, apps, request)
	return apps, out.String(), err
}

func TestAnAgentCannotSayYesForAPerson(t *testing.T) {
	// The check itself is the real one here: this is how one agent says it is one.
	t.Setenv("CLAUDECODE", "1")
	wish := appinstall.Wish{Action: appinstall.ActionRemove, DeleteData: true}
	for how, request := range map[string]scenariocli.AppChangeRequest{"--yes": {Yes: true}, "--plan": {Digest: "abc"}} {
		apps, _, err := change(t, &doer{}, wish, request)
		if !errors.Is(err, appinstall.ErrNeedsPerson) || len(apps.done) != 0 {
			t.Errorf("%s: did %v, %v", how, apps.done, err)
			continue
		}
		if text := err.Error(); !strings.Contains(text, "This is what happens.") || !strings.Contains(text, "--plan abc") || appinstall.NewFailure(err).Code != "needs_person" {
			t.Errorf("%s: an agent has nothing to hand over: %s", how, text)
		}
	}
	if _, text, err := change(t, &doer{}, wish, scenariocli.AppChangeRequest{}); err != nil || !strings.Contains(text, "This is what happens.") {
		t.Errorf("an agent may look at the plan: %q, %v", text, err)
	}
	if apps, _, err := change(t, &doer{harmless: true}, appinstall.Wish{Action: appinstall.ActionUpdate}, scenariocli.AppChangeRequest{Yes: true}); err != nil || len(apps.done) != 1 {
		t.Errorf("an ordinary update: did %v, %v", apps.done, err)
	}
}

func TestAPersonCanSayYes(t *testing.T) {
	was := callerIsAgent
	callerIsAgent = func() string { return "" }
	t.Cleanup(func() { callerIsAgent = was })
	if apps, _, err := change(t, &doer{}, appinstall.Wish{Action: appinstall.ActionRemove, DeleteData: true}, scenariocli.AppChangeRequest{Digest: "abc"}); err != nil || len(apps.done) != 1 {
		t.Errorf("did %v, %v", apps.done, err)
	}
}
