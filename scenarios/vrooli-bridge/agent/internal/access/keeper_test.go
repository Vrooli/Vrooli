package access

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/platform-go/nodestate"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

type desk struct {
	err    error
	heard  []*accessv1.ReportAnswerRequest
	proofs []string
}

func (d *desk) ReportAnswer(_ context.Context, request *connect.Request[accessv1.ReportAnswerRequest]) (*connect.Response[accessv1.ReportAnswerResponse], error) {
	if d.err != nil {
		return nil, d.err
	}
	d.heard, d.proofs = append(d.heard, request.Msg), append(d.proofs, request.Header().Get("Proof"))
	return connect.NewResponse(&accessv1.ReportAnswerResponse{}), nil
}

func office(t *testing.T) (*Keeper, *desk, *time.Time) {
	t.Helper()
	dir, now := t.TempDir(), noon
	if err := os.WriteFile(nodestate.ControlPlaneKeyPath(dir), []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	front := &desk{}
	return New(Config{NodeID: "office", StateDir: dir, Reporter: front, Headers: func() http.Header { return http.Header{"Proof": {"mine"}} }, Now: func() time.Time { return now }}), front, &now
}

func question() *channelv1.AccessAsk {
	return &channelv1.AccessAsk{AskId: "ask-1", Level: nodestate.LevelFull, Reason: "to update\nyour apps\u202e", AskedBy: "Demo", AskedAt: timestamppb.New(noon), ExpiresAt: timestamppb.New(noon.Add(time.Hour))}
}

func waiting(t *testing.T, k *Keeper) []nodestate.AccessEntry {
	t.Helper()
	entries, err := nodestate.AccessAsks(k.cfg.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestAnAnswerComesBackAndNothingIsAnsweredWithoutAPerson(t *testing.T) {
	keeper, front, now := office(t)
	keeper.Handle(t.Context(), question())
	keeper.look(t.Context())
	if len(front.heard) != 1 || front.heard[0].GetAnsweredAt() != nil || front.heard[0].GetAllowed() {
		t.Fatalf("before anybody answered it says %v", front.heard)
	}
	entries := waiting(t, keeper)
	if len(entries) != 1 || strings.ContainsAny(entries[0].Reason, "\n\u202e") {
		t.Fatalf("it keeps %+v", entries)
	}
	if _, err := nodestate.AnswerAccessAsk(keeper.cfg.StateDir, "ask-1", true, "me", noon); err != nil {
		t.Fatal(err)
	}
	// The control plane is off: the answer waits.
	front.err = connect.NewError(connect.CodeUnavailable, errors.New("off"))
	keeper.look(t.Context())
	if len(waiting(t, keeper)) != 1 {
		t.Fatal("the answer is lost")
	}
	front.err = nil
	keeper.look(t.Context())
	if len(front.heard) != 1 {
		t.Fatal("it does not leave the control plane alone")
	}
	*now = noon.Add(restAfter)
	keeper.look(t.Context())
	last := front.heard[len(front.heard)-1]
	if !last.GetAllowed() || last.GetNodeId() != "office" || last.GetAnsweredBy() != "me" || front.proofs[1] != "mine" {
		t.Errorf("it reports %v with %v", last, front.proofs)
	}
	if len(waiting(t, keeper)) != 0 {
		t.Error("it goes on reporting")
	}
}

func TestAQuestionThatIsOverIsForgotten(t *testing.T) {
	keeper, _, now := office(t)
	keeper.Handle(t.Context(), question())
	*now = noon.Add(time.Hour)
	keeper.look(t.Context())
	if len(waiting(t, keeper)) != 0 {
		t.Error("it is still shown")
	}
	keeper.Handle(t.Context(), question())
	withdrawn := question()
	withdrawn.Withdrawn = true
	keeper.Handle(t.Context(), withdrawn)
	if len(waiting(t, keeper)) != 0 {
		t.Error("a withdrawn question is still shown")
	}
	// The other side forgot it after the yes: nothing goes on for ever.
	*now = noon
	keeper.Handle(t.Context(), question())
	if _, err := nodestate.AnswerAccessAsk(keeper.cfg.StateDir, "ask-1", true, "me", noon); err != nil {
		t.Fatal(err)
	}
	keeper.cfg.Reporter = &desk{err: connect.NewError(connect.CodeNotFound, errors.New("no"))}
	keeper.look(t.Context())
	if len(waiting(t, keeper)) != 0 {
		t.Error("it asks for ever")
	}
}
