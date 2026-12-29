package actions

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/actions"
	domain "prompt-manager/internal/actions"
	"prompt-manager/internal/store"
)

type listStore struct{ domain.ActionStore }

func (listStore) List(context.Context) ([]store.Action, error) {
	return []store.Action{{ID: "one", Pack: "saved"}, {ID: "two", Pack: "other"}}, nil
}

func TestListActionsResponse(t *testing.T) {
	h := connectHandler{legacy: domain.NewHandlers(domain.NewService(listStore{}, nil))}
	for pack, want := range map[string]int{"": 2, "saved": 1, "missing": 0} {
		got, err := h.ListActions(context.Background(), connect.NewRequest(&pb.ListActionsRequest{Pack: pack}))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Msg.Actions) != want || (want == 1 && got.Msg.Actions[0].Id != "one") {
			t.Fatalf("pack %q got %v", pack, got.Msg)
		}
	}
}
