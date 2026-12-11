package cost

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cost"
	costconnect "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cost/cost_v1connect"
	"google.golang.org/protobuf/proto"

	internal "nutrition-planner/internal/cost"
	"nutrition-planner/internal/workspace"
)

func TestPriceObservationPreservesAcquisitionConditionsAndScope(t *testing.T) {
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	for _, schema := range []string{workspace.Schema(), Schema()} {
		_, err := db.ExecContext(ctx, schema)
		require.NoError(t, err)
	}
	clock := schedule.NewFake(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC))
	workspaces := workspace.NewService(workspace.NewSQLiteRepository(db, clock))
	createWorkspace := func(name, owner string) string {
		t.Helper()
		ws, err := workspaces.Create(ctx, workspace.CreateInput{Name: name, OwnerSubject: owner})
		require.NoError(t, err)
		return ws.ID
	}
	primary := createWorkspace("Home", workspace.LocalOwnerSubject)
	other := createWorkspace("Demo", workspace.LocalOwnerSubject)
	restricted := createWorkspace("Foreign", "another-owner")

	router := mux.NewRouter()
	ModuleWithRepository(internal.NewSQLiteRepository(db), workspaces, nil).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := costconnect.NewCostServiceClient(server.Client(), server.URL)

	input := &v1.CreatePriceObservationRequest{
		WorkspaceId: primary, ItemId: "oats", ProductId: "store-oats", PackageLabel: "Large bag",
		PackageAmount: "1.25", PackageUnit: "kg", PriceMinor: 549, Currency: "USD", CurrencyExponent: 2,
		Retailer: "Market", ObservedAt: "2026-11-30T12:00:00-05:00", ValidThrough: "2026-12-02T20:00:00-05:00",
		Available: true, MembershipRequired: true, CouponRequired: true, MinimumBuy: "2", Source: "receipt:market-42",
	}
	create := func(req *v1.CreatePriceObservationRequest) *v1.PriceObservation {
		t.Helper()
		result, err := client.CreatePriceObservation(ctx, connect.NewRequest(req))
		require.NoError(t, err)
		return result.Msg.Observation
	}
	saved := create(input)
	want := &v1.PriceObservation{
		Id: saved.Id, WorkspaceId: primary, ItemId: "oats", ProductId: "store-oats", PackageLabel: "Large bag",
		PackageAmount: "1.25", PackageUnit: "kg", PriceMinor: 549, Currency: "USD", CurrencyExponent: 2,
		Retailer: "Market", ObservedAt: "2026-11-30T17:00:00Z", ValidThrough: "2026-12-03T01:00:00Z",
		Available: true, MembershipRequired: true, CouponRequired: true, MinimumBuy: "2", Source: "receipt:market-42",
	}
	require.NotEmpty(t, saved.Id)
	require.Truef(t, proto.Equal(want, saved), "stored observation: %v", saved)

	otherOffer := proto.CloneOf(input)
	otherOffer.WorkspaceId = other
	otherOffer.PriceMinor = 299
	create(otherOffer)
	unrelated := proto.CloneOf(input)
	unrelated.ItemId = "rice"
	unrelated.ValidThrough = ""
	unrelated.Available = false
	rice := create(unrelated)
	require.Empty(t, rice.ValidThrough)
	require.False(t, rice.Available)

	list := func(workspace, item string) []*v1.PriceObservation {
		t.Helper()
		result, err := client.ListPriceObservations(ctx, connect.NewRequest(&v1.ListPriceObservationsRequest{WorkspaceId: workspace, ItemId: item}))
		require.NoError(t, err)
		return result.Msg.Observations
	}
	offers := list(primary, "oats")
	require.Len(t, offers, 1)
	require.True(t, proto.Equal(want, offers[0]))
	require.Len(t, list(primary, ""), 2)
	otherOffers := list(other, "oats")
	require.Len(t, otherOffers, 1)
	require.EqualValues(t, 299, otherOffers[0].PriceMinor)

	for _, test := range []struct {
		workspace string
		code      connect.Code
	}{{"", connect.CodeInvalidArgument}, {"missing", connect.CodeNotFound}, {restricted, connect.CodePermissionDenied}} {
		_, err := client.ListPriceObservations(ctx, connect.NewRequest(&v1.ListPriceObservationsRequest{WorkspaceId: test.workspace}))
		require.Equal(t, test.code, connect.CodeOf(err))
	}
	for _, test := range []struct {
		name   string
		mutate func(*v1.CreatePriceObservationRequest)
	}{
		{"invalid package amount", func(req *v1.CreatePriceObservationRequest) { req.PackageAmount = "big bag" }},
		{"invalid observation time", func(req *v1.CreatePriceObservationRequest) { req.ObservedAt = "yesterday" }},
		{"invalid end of validity", func(req *v1.CreatePriceObservationRequest) { req.ValidThrough = "tomorrow" }},
		{"invalid currency exponent", func(req *v1.CreatePriceObservationRequest) { req.CurrencyExponent = -1 }},
		{"missing source", func(req *v1.CreatePriceObservationRequest) { req.Source = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			in := proto.CloneOf(input)
			test.mutate(in)
			_, err := client.CreatePriceObservation(ctx, connect.NewRequest(in))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
	require.Len(t, list(primary, "oats"), 1)
}
