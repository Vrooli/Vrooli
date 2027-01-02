package shops

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"deployment-manager/internal/shops"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func pluginProfile() destinationConfig {
	return destinationConfig{PackageID: "0123456789abcdef", SourceRevision: strings.Repeat("b", 40), SHA: strings.Repeat("a", 64), Version: "1.3.1", Coordinate: "https://registry.example/v2/team/tides/manifests/stable"}
}

func TestPluginCoordinatesBindTheApproval(t *testing.T) {
	c := pluginProfile()
	for _, value := range []string{"http://registry.example/v2/tides/manifests/stable", "https://secret@registry.example/v2/tides/manifests/stable", c.Coordinate + "?token=x", c.Coordinate + "#fragment", "https://registry.example/v2/../manifests/stable", strings.Replace(c.Coordinate, "stable", "latest", 1)} {
		other := c
		other.Coordinate = value
		if other.validPlugin() {
			t.Errorf("accepted %s", value)
		}
	}
	for _, change := range []func(*destinationConfig){
		func(v *destinationConfig) { v.PackageID = "1111111111111111" },
		func(v *destinationConfig) { v.SourceRevision = strings.Repeat("c", 40) },
		func(v *destinationConfig) { v.Coordinate = strings.Replace(v.Coordinate, "team", "other", 1) },
	} {
		other := c
		change(&other)
		if !other.validPlugin() || other.approval() == c.approval() {
			t.Fatal("destination change did not invalidate approval")
		}
	}
}

func TestPluginListingRequiresAnExactOwnerRead(t *testing.T) {
	c := pluginProfile()
	a, q := destinationFixture(t, c, "dir", "tool")
	ctx := context.WithValue(t.Context(), ownerSession{}, "Bearer signed-in")
	target := pluginPublication{q.App, c.SourceRevision, "sha256:" + c.SHA, c.Coordinate, "stable"}
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer signed-in" {
			t.Error("missing owner session")
		}
		endpoint := "/api/v1/package/" + c.PackageID
		switch r.Method + " " + r.URL.RequestURI() {
		case "GET " + endpoint:
			json.NewEncoder(w).Encode(map[string]any{"package": map[string]string{"id": c.PackageID, "scenario": q.App, "source_revision": c.SourceRevision, "digest": target.Digest}})
		case "POST " + endpoint + "/publication":
			var sent pluginDecision
			if err := json.NewDecoder(r.Body).Decode(&sent); err != nil || sent.pluginPublication != target || sent.ProfileID != q.Profile {
				t.Error(sent, err)
			}
			writes.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"published": true, "confirmation_reference": target.Coordinate, "coordinate": target.Coordinate, "digest": target.Digest})
		case "GET " + endpoint + "/publication?channel=stable":
			json.NewEncoder(w).Encode(map[string]any{"listed": true, "channel": "stable", "coordinate": target.Coordinate, "digest": target.Digest, "scenario": q.App, "source_revision": target.SourceRevision, "package_id": c.PackageID})
		default:
			t.Error(r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a.Resolve = func(_ context.Context, name string) (string, error) {
		if name != "scenario-to-plugin" {
			t.Fatal(name)
		}
		return server.URL, nil
	}
	act := func(key, action, want string) {
		t.Helper()
		req := q
		req.Key, req.Action = key, action
		got, err := a.Ledger.Call(ctx, req, a)
		if err != nil || got.State != want {
			t.Fatalf("%s: %+v %v", key, got, err)
		}
	}
	act("check", "check", "ready")
	act("submit", "open", "waiting")
	act("submit", "open", "waiting")
	req := q
	req.Key, req.Action = "duplicate", "open"
	if _, err := a.Ledger.Call(ctx, req, a); !errors.Is(err, shops.ErrUnresolved) {
		t.Fatal(err)
	}
	act("read", "observe", "listed")
	act("remove", "withdraw", "refused")
	current, err := a.Ledger.Latest(ctx, q.App, q.Shop, q.Platform, q.Channel, q.Profile)
	if err != nil || current == nil || current.State != "listed" || writes.Load() != 1 {
		t.Fatal(current, err, writes.Load())
	}
	v := View{Shop: ramp.Shop{ID: "dir"}, State: current.State, Receipt: current}
	if err := a.Project(ctx, &v, q.App, q.Platform, q.Channel); err != nil || !slices.Equal(v.Actions, []string{"check", "observe"}) || len(v.Parts) != 1 {
		t.Fatal(v, err)
	}
}

func TestPluginUnconfirmedPublicationNeedsMatchingObservation(t *testing.T) {
	c := pluginProfile()
	a, q := destinationFixture(t, c, "dir", "tool")
	var mode atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			json.NewEncoder(w).Encode(map[string]string{"refusal": "PLG-DIST-GATE: do not expose owner diagnostics"})
		case 1:
			json.NewEncoder(w).Encode(map[string]string{"refusal": "PLG-DIST-CONFIRM: acknowledgement lost"})
		default:
			report := map[string]any{"package_id": c.PackageID, "scenario": "tides", "source_revision": c.SourceRevision, "digest": "sha256:" + c.SHA, "channel": "stable", "coordinate": c.Coordinate, "listed": true}
			switch mode.Load() {
			case 2:
				report["coordinate"] = "https://other.example/v2/team/tides/manifests/stable"
			case 3:
				report["digest"] = "sha256:" + strings.Repeat("0", 64)
			case 4:
				delete(report, "listed")
			case 5:
				report["listed"] = false
			}
			json.NewEncoder(w).Encode(report)
		}
	}))
	defer server.Close()
	a.Resolve = func(context.Context, string) (string, error) { return server.URL, nil }
	for i, want := range []string{"refused", "not_sure", "refused", "refused", "refused", "needs_you", "listed"} {
		mode.Store(int32(i))
		req := q
		req.Key = t.Name() + string(rune('a'+i))
		req.Action = "observe"
		if i < 2 {
			req.Action = "open"
		}
		receipt, err := a.Ledger.Call(t.Context(), req, a)
		if err != nil || receipt.State != want || strings.Contains(receipt.Message, "owner diagnostics") {
			t.Fatal(i, receipt, err)
		}
		var outstanding int
		if err := a.Ledger.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM shop_calls WHERE uncertain=1").Scan(&outstanding); err != nil || (outstanding == 1) != (i > 0 && i < 6) {
			t.Fatal(i, outstanding, err)
		}
	}
}
