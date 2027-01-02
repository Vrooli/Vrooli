package shops_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"deployment-manager/handlers/shops"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/modules"
	"deployment-manager/profiles"
	"deployment-manager/releases"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestPrepareDesktopDestinationWithoutReleaseHistory(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := modules.Initialize(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	profileRepo := profiles.NewSQLRepository(db)
	if _, err := profileRepo.Create(t.Context(), &profiles.Profile{ID: "first", Scenario: "landing-page-business-suite", Name: "first", Tiers: []int{2}, Settings: map[string]any{"delivery_target": "desktop"}}); err != nil {
		t.Fatal(err)
	}
	cfgRepo := profiles.NewSQLLPBSReleaseConfigRepository(db)
	cfg := &profiles.LPBSReleaseConfig{ProfileID: "first", LPBSAppKey: "hidden", LPBSRemoteProfile: "site", LPBSDomain: "https://hidden.example", DefaultChannel: "stable"}
	if err := cfgRepo.Upsert(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	head := &projectionHead{}
	rr := releases.NewSQLRepository(db)
	site := shops.Website{Profiles: profileRepo, Config: cfgRepo, Client: head, Releases: rr}
	h := shops.Handler{Adapters: map[string]ramp.ShopAdapter{"website": site}}
	router := mux.NewRouter()
	h.RegisterRoutes(router)
	const session = "test-only"
	auth := authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(session, authz.ReadCapability, authz.WriteCapability)}}
	send := func(body string, signed bool, want int) string {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/shops/website/destination", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:8787"
		if signed {
			req.Header.Set("X-Vrooli-Local-Session", session)
		}
		out := httptest.NewRecorder()
		authn.Middleware(auth)(router).ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("got %d want %d, %s", out.Code, want, out.Body.String())
		}
		if want != http.StatusOK {
			return ""
		}
		var result struct {
			Destination releases.DestinationRevisionRecord
		}
		if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		var requested struct{ Profile string }
		if err := json.Unmarshal([]byte(body), &requested); err != nil {
			t.Fatal(err)
		}
		expected, err := cfgRepo.Get(t.Context(), requested.Profile)
		if err != nil || expected == nil {
			t.Fatal("missing profile configuration", err)
		}
		d := result.Destination
		saved, err := rr.GetDestinationRevision(t.Context(), d.ID)
		if err != nil || saved == nil || saved.Revision != d.Revision || d.Revision.ConfigurationDigest != expected.ConfigurationDigest() || d.Revision.DestinationID != "site" || d.Revision.Channel != "stable" {
			t.Fatalf("invalid destination %+v %v", d, err)
		}
		return d.ID
	}
	const body = `{"app":"landing-page-business-suite","profile":"first","profile_version":1}`
	send(body, false, 403)
	for _, app := range []string{"web-console", "system-monitor"} {
		id := app + "/desktop"
		if _, err := profileRepo.Create(t.Context(), &profiles.Profile{ID: id, Scenario: app, Name: app, Tiers: []int{2}, Settings: map[string]any{"delivery_target": "desktop"}}); err != nil {
			t.Fatal(err)
		}
		candidateConfig := *cfg
		candidateConfig.ProfileID = id
		if err := cfgRepo.Upsert(t.Context(), &candidateConfig); err != nil {
			t.Fatal(err)
		}
		want := 409
		if app == "web-console" {
			want = 200
		}
		send(strings.NewReplacer("landing-page-business-suite", app, "first", id).Replace(body), true, want)
	}
	send(strings.ReplaceAll(body, "landing-page-business-suite", "elsewhere"), true, 409)
	send(strings.ReplaceAll(body, ":1", ":2"), true, 409)
	zero := send(body, true, 200)
	record, err := rr.GetDestinationRevision(t.Context(), zero)
	if err != nil || record.Revision.ExpectedChannelRevision != "0" || send(body, true, 200) != zero {
		t.Fatal("first destination must be pinned and idempotent")
	}
	head.head.Revision = 8
	updated := send(body, true, 200)
	if updated == zero {
		t.Fatal("ignored current website revision")
	}
	cfg.LPBSAppKey = "other"
	if err := cfgRepo.Upsert(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	send(body, true, 502)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM releases").Scan(&count); err != nil || count != 0 {
		t.Fatalf("destination preparation published a release: %v", err)
	}
}

func TestDesktopCandidateOnlyOffersAppImageQualification(t *testing.T) {
	for _, test := range []struct{ app, profile, format, blocker string }{
		{"landing-page-business-suite", "suite/desktop", "appimage", ""},
		{"web-console", "web-console/staging", "", "cloud staging only"},
		{"web-console", "console/desktop", "appimage", ""},
		{"system-monitor", "monitor/desktop", "", "signed Electron project"},
		{"another-app", "another-app/desktop", "", "no signed desktop"},
	} {
		got := releases.DesktopCandidateFor(test.app, test.profile)
		if got.Format != test.format || !strings.Contains(got.Blocker, test.blocker) || (test.blocker == "" && got.Blocker != "") {
			t.Errorf("%s wrong capability %+v", test.profile, got)
		}
	}
}
