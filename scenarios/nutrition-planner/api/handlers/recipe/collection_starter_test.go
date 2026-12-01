package recipe

import (
	"context"
	"database/sql"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	_ "modernc.org/sqlite"

	internal "nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"
)

func TestRecipeCollectionActionsAndStarterErrors(t *testing.T) {
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: "owner", Verified: true})
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{workspace.Schema(), internal.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	clock := schedule.System()
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	ws, err := workspaces.Create(context.Background(), workspace.CreateInput{Name: "Personal", OwnerSubject: workspace.LocalOwnerSubject})
	if err != nil {
		t.Fatal(err)
	}
	h := NewConnectHandler(internal.NewService(internal.NewSQLiteRepository(db, clock)), workspaces, nil)
	created, err := h.CreateRecipe(ctx, connect.NewRequest(&v1.CreateRecipeRequest{WorkspaceId: ws.ID, Name: "Lentil soup"}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Msg.Recipe.Id
	favorite, err := h.SetRecipeFavorite(ctx, connect.NewRequest(&v1.SetRecipeFavoriteRequest{WorkspaceId: ws.ID, Id: id, Favorite: true}))
	if err != nil || !favorite.Msg.Favorite {
		t.Fatalf("favorite response=%v err=%v", favorite, err)
	}
	forked, err := h.ForkRecipeDraft(ctx, connect.NewRequest(&v1.ForkRecipeDraftRequest{WorkspaceId: ws.ID, SourceId: id, SourceRevision: 1, Name: "Lentil soup draft", IdempotencyKey: "fork-1"}))
	if err != nil || forked.Msg.Recipe.Name != "Lentil soup draft" || forked.Msg.Recipe.AdaptedFrom.RecipeId != id {
		t.Fatalf("fork response=%v err=%v", forked, err)
	}
	archived, err := h.SetRecipeArchived(ctx, connect.NewRequest(&v1.SetRecipeArchivedRequest{WorkspaceId: ws.ID, Id: id, ExpectedRevision: 1, Archived: true}))
	if err != nil || !archived.Msg.Recipe.Archived {
		t.Fatalf("archive response=%v err=%v", archived, err)
	}
	_, err = h.GetStarterRecipe(ctx, connect.NewRequest(&v1.GetStarterRecipeRequest{WorkspaceId: ws.ID, SourceKey: "missing", SourceRevision: 1}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("unknown starter source error=%v, want not found", err)
	}
	_, err = h.SaveStarterRecipe(ctx, connect.NewRequest(&v1.SaveStarterRecipeRequest{WorkspaceId: ws.ID, SourceKey: "missing", SourceRevision: 1}))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("missing save operation error=%v, want unavailable", err)
	}
}

func TestRecipeCollectionErrorMapsDomainFailures(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want connect.Code
	}{
		{"invalid", internal.ErrInvalid{Field: "name", Reason: "required"}, connect.CodeInvalidArgument},
		{"not found", internal.ErrNotFound{ID: "r1"}, connect.CodeNotFound},
		{"forbidden", internal.ErrForbidden{ID: "r1"}, connect.CodePermissionDenied},
		{"revision conflict", internal.ErrConflict{ID: "r1", Expected: 1, Actual: 2}, connect.CodeAborted},
		{"draft conflict", internal.ErrDraftConflict{}, connect.CodeAborted},
		{"idempotency conflict", internal.ErrIdempotencyConflict{Key: "k"}, connect.CodeAlreadyExists},
		{"unexpected", context.DeadlineExceeded, connect.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := connect.CodeOf(collectionError(tc.err)); got != tc.want {
				t.Fatalf("mapped code=%v, want %v", got, tc.want)
			}
		})
	}
	if got := connect.CodeOf(starterError(context.DeadlineExceeded)); got != connect.CodeInternal {
		t.Fatalf("unexpected starter error mapped to %v", got)
	}
}
