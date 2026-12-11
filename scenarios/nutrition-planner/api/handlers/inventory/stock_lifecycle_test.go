package inventory

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory"
	inventoryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory/inventory_v1connect"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	internal "nutrition-planner/internal/inventory"
	"nutrition-planner/internal/workspace"
)

type stockFixture struct {
	dsn                     string
	db                      *sql.DB
	server                  *httptest.Server
	client                  inventoryconnect.InventoryServiceClient
	home, other, restricted string
}

func mountStock(t *testing.T) *stockFixture {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "stock.db"), storage.SQLiteTuning{TxLock: "immediate"})
	require.NoError(t, err)
	f := &stockFixture{dsn: dsn}
	t.Cleanup(func() {
		if f.server != nil {
			f.server.Close()
		}
		if f.db != nil {
			_ = f.db.Close()
		}
	})
	workspaces := f.open(t)
	for _, target := range []struct {
		id          *string
		name, owner string
	}{
		{&f.home, "Home", workspace.LocalOwnerSubject},
		{&f.other, "Demo", workspace.LocalOwnerSubject},
		{&f.restricted, "Foreign", "another-owner"},
	} {
		ws, err := workspaces.Create(context.Background(), workspace.CreateInput{Name: target.name, OwnerSubject: target.owner})
		require.NoError(t, err)
		*target.id = ws.ID
	}
	return f
}

func (f *stockFixture) open(t *testing.T) workspace.Service {
	t.Helper()
	db, err := sql.Open("sqlite", f.dsn)
	require.NoError(t, err)
	f.db = db
	db.SetMaxOpenConns(1)
	require.NoError(t, database.EnsureSchemas(context.Background(), db,
		database.SchemaProviderFunc(workspace.Schema), database.SchemaProviderFunc(Schema)))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, schedule.System()))
	router := mux.NewRouter()
	ModuleWithRepository(internal.NewSQLiteRepository(db), workspaces, nil).Mount(router)
	f.server = httptest.NewServer(router)
	f.client = inventoryconnect.NewInventoryServiceClient(f.server.Client(), f.server.URL)
	return workspaces
}

func (f *stockFixture) restart(t *testing.T) {
	t.Helper()
	f.server.Close()
	require.NoError(t, f.db.Close())
	f.open(t)
}

func (f *stockFixture) events(t *testing.T, workspaceID string) []*v1.InventoryEvent {
	t.Helper()
	response, err := f.client.ListEvents(context.Background(), connect.NewRequest(&v1.ListEventsRequest{WorkspaceId: workspaceID}))
	require.NoError(t, err)
	return response.Msg.Events
}

func TestMountedBatchChangesUsePinnedRecipeAndReplayOnce(t *testing.T) {
	ctx := context.Background()
	f := mountStock(t)
	_, err := f.client.RecordEvent(ctx, connect.NewRequest(&v1.RecordEventRequest{
		WorkspaceId: f.home, Id: "grain-purchase", Kind: "purchase", ItemId: "rice", Amount: "400",
		Unit: "g", CreatedAt: "2026-11-30T12:00:00-05:00",
	}))
	require.NoError(t, err)

	prepare := &v1.PrepareBatchRequest{
		WorkspaceId: f.home, EventId: "cook-rice", BatchId: "rice-batch", RecipeId: "rice-bowl",
		RecipeRevision: 7, YieldAmount: "4.5", Unit: "servings",
		Requirements: []*v1.PrepareRequirement{{ItemId: "rice", Amount: "250", Unit: "g"}},
	}
	for _, test := range []struct {
		name   string
		mutate func(*v1.PrepareBatchRequest)
	}{
		{"unreadable yield", func(req *v1.PrepareBatchRequest) { req.YieldAmount = "several" }},
		{"unreadable requirement", func(req *v1.PrepareBatchRequest) { req.Requirements[0].Amount = "handful" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := proto.CloneOf(prepare)
			test.mutate(input)
			_, err := f.client.PrepareBatch(ctx, connect.NewRequest(input))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}

	invalidRequirement := proto.CloneOf(prepare)
	invalidRequirement.Requirements = append(invalidRequirement.Requirements, &v1.PrepareRequirement{ItemId: "beans", Amount: "0", Unit: "g"})
	_, err = f.client.PrepareBatch(ctx, connect.NewRequest(invalidRequirement))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Len(t, f.events(t, f.home), 1, "failed preparation must roll back its first ingredient movement")

	created, err := f.client.PrepareBatch(ctx, connect.NewRequest(prepare))
	require.NoError(t, err)
	want := &v1.Batch{Id: "rice-batch", RecipeId: "rice-bowl", RecipeRevision: 7, YieldAmount: "4.5", AvailableAmount: "4.5", Unit: "servings",
		PreparationCost: &v1.PreparationCost{TotalIngredients: 1}, CostPerServing: &v1.PreparationCost{TotalIngredients: 1}}
	require.True(t, proto.Equal(want, created.Msg.Batch))
	retry, err := f.client.PrepareBatch(ctx, connect.NewRequest(prepare))
	require.NoError(t, err)
	require.True(t, proto.Equal(want, retry.Msg.Batch))
	for _, mutate := range []func(*v1.PrepareBatchRequest){
		func(req *v1.PrepareBatchRequest) { req.YieldAmount = "4" },
		func(req *v1.PrepareBatchRequest) { req.Requirements[0].Amount = "251" },
		func(req *v1.PrepareBatchRequest) { req.Requirements[0].Unit = "kg" },
		func(req *v1.PrepareBatchRequest) { req.Requirements = nil },
		func(req *v1.PrepareBatchRequest) { req.BatchId = "another-batch" },
		func(req *v1.PrepareBatchRequest) { req.EventId = "another-preparation" },
	} {
		changed := proto.CloneOf(prepare)
		mutate(changed)
		_, err = f.client.PrepareBatch(ctx, connect.NewRequest(changed))
		require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	}
	wrongRecipe := proto.CloneOf(prepare)
	wrongRecipe.RecipeRevision++
	_, err = f.client.PrepareBatch(ctx, connect.NewRequest(wrongRecipe))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	portion := &v1.ConsumeBatchPortionRequest{WorkspaceId: f.home, EventId: "lunch", BatchId: "rice-batch", RecipeId: "rice-bowl", Amount: "1.5", Unit: "servings"}
	badPortion := proto.CloneOf(portion)
	badPortion.Amount = "a bite"
	_, err = f.client.ConsumeBatchPortion(ctx, connect.NewRequest(badPortion))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	foreignPortion := proto.CloneOf(portion)
	foreignPortion.WorkspaceId = f.other
	_, err = f.client.ConsumeBatchPortion(ctx, connect.NewRequest(foreignPortion))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	for range 2 {
		consumed, err := f.client.ConsumeBatchPortion(ctx, connect.NewRequest(portion))
		require.NoError(t, err)
		require.Equal(t, "3", consumed.Msg.Batch.AvailableAmount)
	}
	changedPayload := proto.CloneOf(portion)
	changedPayload.Amount = "2"
	_, err = f.client.ConsumeBatchPortion(ctx, connect.NewRequest(changedPayload))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	restore := proto.CloneOf(portion)
	restore.EventId, restore.Amount = "lunch-return", "0.5"
	for range 2 {
		restored, err := f.client.UndoBatchPortion(ctx, connect.NewRequest(restore))
		require.NoError(t, err)
		require.Equal(t, "3.5", restored.Msg.Batch.AvailableAmount)
	}

	correction := &v1.CorrectBatchYieldRequest{WorkspaceId: f.home, EventId: "measure-rice", BatchId: "rice-batch", YieldAmount: "6", Unit: "servings"}
	for _, amount := range []string{"unknown", "-1"} {
		input := proto.CloneOf(correction)
		input.YieldAmount = amount
		_, err := f.client.CorrectBatchYield(ctx, connect.NewRequest(input))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	belowUsed := proto.CloneOf(correction)
	belowUsed.YieldAmount = "0.5"
	_, err = f.client.CorrectBatchYield(ctx, connect.NewRequest(belowUsed))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	for range 2 {
		corrected, err := f.client.CorrectBatchYield(ctx, connect.NewRequest(correction))
		require.NoError(t, err)
		require.Equal(t, "6", corrected.Msg.Batch.YieldAmount)
		require.Equal(t, "5", corrected.Msg.Batch.AvailableAmount, "one used portion remains accounted for")
	}

	f.restart(t)
	want.YieldAmount, want.AvailableAmount = "6", "5"
	replayed, err := f.client.CorrectBatchYield(ctx, connect.NewRequest(correction))
	require.NoError(t, err)
	require.True(t, proto.Equal(want, replayed.Msg.Batch))
	listed, err := f.client.ListBatches(ctx, connect.NewRequest(&v1.ListEventsRequest{WorkspaceId: f.home}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.Batches, 1)
	require.True(t, proto.Equal(want, listed.Msg.Batches[0]))
	other, err := f.client.ListBatches(ctx, connect.NewRequest(&v1.ListEventsRequest{WorkspaceId: f.other}))
	require.NoError(t, err)
	require.Empty(t, other.Msg.Batches)
	require.Empty(t, f.events(t, f.other))
	for _, test := range []struct {
		workspace string
		code      connect.Code
	}{{"", connect.CodeInvalidArgument}, {"missing", connect.CodeNotFound}, {f.restricted, connect.CodePermissionDenied}} {
		_, err := f.client.ListBatches(ctx, connect.NewRequest(&v1.ListEventsRequest{WorkspaceId: test.workspace}))
		require.Equal(t, test.code, connect.CodeOf(err))
	}

	events := f.events(t, f.home)
	require.Len(t, events, 5)
	kinds, amounts := map[string]string{}, map[string]string{}
	for _, event := range events {
		kinds[event.Id], amounts[event.Id] = event.Kind, event.Amount
		require.Equal(t, f.home, event.WorkspaceId)
	}
	require.Equal(t, map[string]string{
		"grain-purchase": "purchase", "cook-rice:rice": "preparation",
		"lunch": "batch_portion", "lunch-return": "batch_portion_undo", "measure-rice": "batch_yield_correction",
	}, kinds)
	require.Equal(t, map[string]string{"grain-purchase": "400", "cook-rice:rice": "250", "lunch": "1.5", "lunch-return": "0.5", "measure-rice": "6"}, amounts)
}

func TestMountedReceiptCanRecoverConfirmationAfterPurchaseIsStored(t *testing.T) {
	ctx := context.Background()
	f := mountStock(t)
	input := &v1.StageReceiptProposalRequest{
		WorkspaceId: f.home, SourceId: "merchant", TransactionId: "receipt-42", LineKey: " line-1 ",
		Description: "Dried beans", ItemId: "beans", Amount: "2.25", Unit: "kg", Price: "6.75",
	}
	stage := func(req *v1.StageReceiptProposalRequest) *v1.ReceiptProposal {
		t.Helper()
		response, err := f.client.StageReceiptProposal(ctx, connect.NewRequest(req))
		require.NoError(t, err)
		return response.Msg.Proposal
	}
	pending := stage(input)
	require.Equal(t, "pending", pending.Status)
	require.Equal(t, "line-1", pending.LineKey)
	require.Equal(t, "6.75", pending.Price)
	require.Equal(t, "2.25", pending.Amount)
	require.NotEmpty(t, pending.EventId)
	require.NotEmpty(t, pending.CreatedAt)
	require.Empty(t, pending.AppliedAt)
	require.True(t, proto.Equal(pending, stage(input)))
	require.Empty(t, f.events(t, f.home))

	conflict := proto.CloneOf(input)
	conflict.Amount = "3"
	_, err := f.client.StageReceiptProposal(ctx, connect.NewRequest(conflict))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	conflict.Amount = "several"
	_, err = f.client.StageReceiptProposal(ctx, connect.NewRequest(conflict))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	list := func(workspaceID string) []*v1.ReceiptProposal {
		t.Helper()
		response, err := f.client.ListReceiptProposals(ctx, connect.NewRequest(&v1.ListReceiptProposalsRequest{WorkspaceId: workspaceID}))
		require.NoError(t, err)
		return response.Msg.Proposals
	}
	apply := func(workspaceID string) (*connect.Response[v1.ReceiptProposalResponse], error) {
		return f.client.ApplyReceiptProposal(ctx, connect.NewRequest(&v1.ApplyReceiptProposalRequest{WorkspaceId: workspaceID, ProposalId: pending.Id}))
	}
	require.Empty(t, list(f.other))
	_, err = apply(f.other)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	_, err = apply(f.restricted)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Simulate an interruption after the purchase is committed but before
	// the proposal can record that it was applied.
	_, err = f.db.ExecContext(ctx, `CREATE TRIGGER interrupt_receipt_confirmation BEFORE UPDATE ON inventory_receipt_proposals
		BEGIN SELECT RAISE(ABORT, 'injected confirmation failure'); END`)
	require.NoError(t, err)
	_, err = apply(f.home)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Len(t, f.events(t, f.home), 1)
	proposals := list(f.home)
	require.Len(t, proposals, 1)
	require.True(t, proto.Equal(pending, proposals[0]))
	_, err = f.db.ExecContext(ctx, "DROP TRIGGER interrupt_receipt_confirmation")
	require.NoError(t, err)

	f.restart(t)
	confirmed, err := apply(f.home)
	require.NoError(t, err)
	require.Equal(t, "applied", confirmed.Msg.Proposal.Status)
	require.NotEmpty(t, confirmed.Msg.Proposal.AppliedAt)
	replayed, err := apply(f.home)
	require.NoError(t, err)
	require.True(t, proto.Equal(confirmed.Msg.Proposal, replayed.Msg.Proposal))
	require.True(t, proto.Equal(confirmed.Msg.Proposal, stage(input)))
	proposals = list(f.home)
	require.Len(t, proposals, 1)
	require.True(t, proto.Equal(confirmed.Msg.Proposal, proposals[0]))

	events := f.events(t, f.home)
	require.Len(t, events, 1)
	require.Equal(t, pending.EventId, events[0].Id)
	require.Equal(t, "purchase", events[0].Kind)
	require.Equal(t, "beans", events[0].ItemId)
	require.Equal(t, "2.25", events[0].Amount)
	require.Equal(t, "kg", events[0].Unit)
	require.Empty(t, f.events(t, f.other))
}
