package server

import (
	"context"
	"crypto/sha256"
	shophandler "deployment-manager/handlers/shops"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/office"
	"deployment-manager/profiles"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// This transport-free store exercises the operator decisions through the
// HTTP handler and the real ledger. Chrome protocol tests live with the adapter.
type reviewStore struct{ shophandler.Destination }

func (s reviewStore) Call(ctx context.Context, q ramp.ShopRequest) (string, string, error) {
	if q.App != "nutrition-planner" || q.Profile != "nooch" || q.Version != "1.2.0" || q.Digest != streetDigest[7:] || q.Shop != "chrome" {
		return "", "", fmt.Errorf("wrong package")
	}
	if q.Action == "put" {
		return "ready_to_send", "Private upload accepted.", nil
	}
	last, err := s.Ledger.LastTransfer(ctx, q)
	if err != nil || last.ApprovalID != q.ApprovalID {
		return "refused", "No matching transfer.", nil
	}
	switch {
	case q.Action == "submit" && last.Action == "put":
		return "in_review", "Sent to Google for review.", nil
	case q.Action == "observe" && last.Action == "submit":
		return "ready", "The staged review passed.", nil
	case q.Action == "open" && last.Action == "submit":
		return "waiting", "Publication requested.", nil
	case q.Action == "observe" && last.Action == "open":
		return "listed", "The public listing is visible.", nil
	}
	return "", "", fmt.Errorf("unexpected store transition")
}

func seedReview(t *testing.T, repo *profiles.SQLRepository, h *shophandler.Handler) {
	t.Helper()
	ctx := t.Context()
	const app = "nutrition-planner"
	settings := map[string]any{"shops": map[string]any{"chrome": map[string]string{
		"version": "1.2.0", "sha256": streetDigest[7:], "publisher_id": "seller", "build_id": "build", "item_id": strings.Repeat("a", 32),
	}}}
	if os.Getenv("NASHIRA_BROWSER_PLUGIN") != "" {
		settings["shops"] = map[string]any{"dir": map[string]string{"package_id": reviewPluginID, "version": "1.2.0", "sha256": streetDigest[7:], "source_revision": reviewRevision, "coordinate": reviewCoordinate}}
	}
	_, err := repo.Create(ctx, &profiles.Profile{ID: "nooch", Settings: settings, Name: "Nooch", Scenario: app, Tiers: []int{2}})
	require.NoError(t, err)
	require.NoError(t, h.Office.Save(ctx, "owner", office.Edit{Kind: "seller", Seller: office.Seller{Kind: "me", Name: "Robin Vale"}}))
	require.NoError(t, h.Office.Save(ctx, "owner", office.Edit{Revision: 1, Kind: "paper", ID: "Chrome Web Store developer", Record: office.Record{Status: "ok"}}))
	draft, err := h.Listings.Get(ctx, app)
	require.NoError(t, err)
	draft.Help = "https://nooch.invalid/help"
	draft.Privacy = "https://nooch.invalid/privacy"
	draft.Brand = "nooch"
	draft.Facts = map[string]ramp.ListingFact{"sharing": {Source: "operator", Value: "No one"}, "collect": {Source: "operator", Value: "Meal plans"}}
	draft.Pictures = []ramp.ListingPicture{{ID: "menu", Shape: "wide", Image: listing.ScenarioArtwork(app).Icon, Version: "1.2.0"}}
	draft.Price = ramp.ListingPrice{}
	_, err = h.Listings.Save(ctx, *draft)
	require.NoError(t, err)
	if os.Getenv("NASHIRA_BROWSER_PLUGIN") != "" {
		seedDirectory(t, repo, h)
		return
	}
	store := reviewStore{shophandler.Destination{Profiles: repo, Ledger: h.Ledger}}
	h.Adapters = map[string]ramp.ShopAdapter{"chrome": store}
	for _, shop := range h.Catalog {
		if shop.ID != "chrome" {
			continue
		}
		v := shophandler.View{Shop: shop, Profile: "nooch"}
		require.NoError(t, store.Project(ctx, &v, app, "extension", "stable"))
		require.NotEmpty(t, v.ApprovalID)
		_, err = h.Ledger.Call(ctx, ramp.ShopRequest{App: app, Profile: "nooch", Channel: "stable", Shop: "chrome", Platform: "extension", Version: v.Version, Digest: v.Digest, ApprovalID: v.ApprovalID, Key: "seed-upload", Action: "put"}, store)
		require.NoError(t, err)
	}
}

const reviewPluginID = "0123456789abcdef"
const reviewCoordinate = "https://registry.example/v2/team/nooch/manifests/stable"
const reviewRevision = "1234567890abcdef1234567890abcdef12345678"

// A loopback Scenario to Plugin substitutes only the upstream API. The
// directory adapter, approvals, listing checks and receipt ledger run here.
func seedDirectory(t *testing.T, repo *profiles.SQLRepository, h *shophandler.Handler) {
	var writes atomic.Int32
	endpoint := "/api/v1/package/" + reviewPluginID
	archive := []byte("private test package")
	archiveSHA := fmt.Sprintf("%x", sha256.Sum256(archive))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := map[string]string{"profile_id": "nooch", "scenario": "nutrition-planner", "source_revision": reviewRevision, "digest": streetDigest, "channel": "stable", "coordinate": reviewCoordinate}
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET /api/v1/preparation/nutrition-planner?download=fedcba9876543210&profile=nooch&sha256=" + archiveSHA:
			_, _ = w.Write(archive)
		case "GET /api/v1/preparation/nutrition-planner?profile=nooch", "POST /api/v1/preparation/nutrition-planner?profile=nooch":
			report := map[string]any{"scenario": "nutrition-planner", "version": "1.2.1", "eligible": true, "tool": "nooch-recipes", "service_client": true, "coordinate": reviewCoordinate}
			if r.Method == "POST" {
				var in map[string]string
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in["action"] != "compose" || in["source_revision"] != "" {
					t.Error("invalid local package request", in, err)
				}
				report["candidate"] = map[string]any{"id": "fedcba9876543210", "version": "1.2.1", "source_revision": "working-tree", "digest": "sha256:" + archiveSHA, "checked_at": "2026-12-26T19:13:00Z", "conformant": true, "rehearsed": true}
			}
			json.NewEncoder(w).Encode(report)
		case "GET " + endpoint:
			json.NewEncoder(w).Encode(map[string]any{"package": map[string]string{"scenario": expected["scenario"], "source_revision": reviewRevision, "digest": streetDigest, "id": reviewPluginID}})
		case "POST " + endpoint + "/publication":
			var target map[string]string
			if err := json.NewDecoder(r.Body).Decode(&target); err != nil || !maps.Equal(target, expected) || writes.Add(1) != 1 {
				t.Error("unexpected publication", target)
				http.Error(w, "wrong target", 400)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"published": true, "coordinate": reviewCoordinate, "confirmation_reference": reviewCoordinate, "digest": streetDigest})
		case "GET " + endpoint + "/publication?channel=stable":
			json.NewEncoder(w).Encode(map[string]any{"scenario": expected["scenario"], "source_revision": reviewRevision, "digest": streetDigest, "coordinate": reviewCoordinate, "package_id": reviewPluginID, "channel": "stable", "listed": writes.Load() == 1})
		default:
			t.Error(r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	h.Adapters = map[string]ramp.ShopAdapter{"dir": shophandler.Destination{Profiles: repo, Ledger: h.Ledger, Resolve: func(_ context.Context, scenario string) (string, error) {
		if scenario != "scenario-to-plugin" {
			return "", fmt.Errorf("unexpected scenario %s", scenario)
		}
		return server.URL, nil
	}}}
}
