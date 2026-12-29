package server

import (
	"context"
	"database/sql"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	businesshandler "deployment-manager/handlers/business"
	listinghandler "deployment-manager/handlers/listing"
	officehandler "deployment-manager/handlers/office"
	profileshandler "deployment-manager/handlers/profiles"
	shopperhandler "deployment-manager/handlers/shopper"
	shophandler "deployment-manager/handlers/shops"
	storepackagehandler "deployment-manager/handlers/storepackage"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/business"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/office"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	"deployment-manager/internal/transport"
	"deployment-manager/profiles"
	"deployment-manager/releases"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	profilesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/profiles/profilesv1connect"
	_ "modernc.org/sqlite"
)

// TestStreetBrowser records the built UI with real handlers and disposable
// SQLite storage. It injects a test principal, isolated sales data and no
// publication adapter. Deployment capture uses live HTTPS and local inventory
// reads. No production Deployment Manager listener or user data is needed.
func TestStreetBrowser(t *testing.T) {
	out := os.Getenv("NASHIRA_BROWSER_OUTPUT")
	if out == "" {
		t.Skip("set NASHIRA_BROWSER_OUTPUT to run the Playwright capture")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_SOURCE_ROOT", root)
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "street.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := modules.Initialize(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	catalog, err := ramp.Shops()
	if err != nil {
		t.Fatal(err)
	}
	repo := profiles.NewSQLRepository(db)
	domain := profileshandler.NewConnectHandler(repo).WithAuthorization(authz.RequireWrite).WithReadAuthorization(authz.RequireRead)
	path, connect := profilesconnect.NewProfilesServiceHandler(domain)
	router := mux.NewRouter()
	if os.Getenv("NASHIRA_BROWSER_DEPLOY") != "" {
		mountDeploymentBrowser(t, router, db)
	} else if os.Getenv("NASHIRA_BROWSER_SETUP") == "" {
		// Shop journeys never probe public infrastructure or use host inventory.
		for path, body := range map[string]string{
			"/api/v1/website":           `{"domain":"shop.example","live":true,"mode":"Waitlist"}`,
			"/api/v1/cloud/deployments": `{"scenario_id":"landing-page-business-suite","deployments":[]}`,
			"/api/v1/builds":            `[]`,
		} {
			router.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}).Methods(http.MethodGet)
		}
	}
	router.PathPrefix(path).Handler(connect)
	if os.Getenv("NASHIRA_BROWSER_SETUP") != "" {
		mountSetupReviews(t, router, db)
	}
	releaseList := releases.NewHandler(releases.NewSQLRepository(db), nil, nil, nil, nil).WithReadAuthorization(authz.RequireRead)
	readOnly := transport.NewHandler(nil, nil, nil, nil, nil, nil, releaseList.ListByProfile, nil, nil, nil).WithReadAuthorization(authz.RequireRead)
	for _, route := range transport.Routes(readOnly) {
		if strings.Contains(route.Path, "ReleasesService") {
			router.PathPrefix(route.Path).Handler(route.Handler)
		}
	}
	papers := office.New(db, catalog)
	drafts := listing.New(db)
	officehandler.Register(router, papers)
	walks := shopper.New(db, nil)
	editor := listinghandler.New(drafts).WithWalks(walks).WithPermissions(papers.Permit)
	if os.Getenv("NASHIRA_BROWSER_ACTIVITY") != "" {
		editor.WithArtwork(withRejectedDesktopIcon(t))
	}
	editor.RegisterRoutes(router)
	shopperhandler.New(walks, drafts).WithRepairs(func(_ context.Context, result *ramp.JourneyResult, step ramp.JourneyStep) (string, error) {
		if result.ScenarioName != "nutrition-planner" || step.ID != "opens" || len(step.Evidence) != 2 {
			t.Errorf("unexpected repair %s %s", result.ScenarioName, step.ID)
		}
		return "repair-092", nil
	}).RegisterRoutes(router)
	businessAPI := businesshandler.Handler{Inbox: business.NewInbox(db, catalog, walks.SupportWalks), Read: func(_ context.Context, month string) (businesshandler.Sales, error) {
		return businesshandler.Sales{Month: month, Sales: []businesshandler.Total{}}, nil
	}}
	shopAPI := &shophandler.Handler{Office: papers, Ledger: shops.Ledger{DB: db}, Listings: drafts, Catalog: catalog}
	if os.Getenv("NASHIRA_BROWSER_DEPLOY") != "" {
		shopAPI.Adapters = map[string]ramp.ShopAdapter{"dir": shophandler.Destination{Profiles: repo}}
	}
	if os.Getenv("NASHIRA_BROWSER_ACTIVITY") != "" {
		seedStreetActivity(t, repo, shopAPI, &businessAPI)
	}
	if os.Getenv("NASHIRA_BROWSER_REVIEW") != "" || os.Getenv("NASHIRA_BROWSER_PLUGIN") != "" {
		seedReview(t, repo, shopAPI)
	}
	if os.Getenv("NASHIRA_BROWSER_SCALE") == "populated" {
		seedPortfolio(t, repo, shopAPI)
	}
	// Keep the owner link off the real installation, including when the
	// optional Plan Manager bundle is unavailable.
	plannerURL := ""
	if dir := os.Getenv("NASHIRA_PLANNER_DIST"); dir != "" {
		assets := http.FileServer(http.Dir(dir))
		planner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/authoring" {
				http.ServeFile(w, r, filepath.Join(dir, "index.html"))
				return
			}
			assets.ServeHTTP(w, r)
		}))
		defer planner.Close()
		plannerURL = planner.URL
	}
	businessAPI.Planner = func(*http.Request) (string, error) { return plannerURL, nil }
	businessAPI.RegisterRoutes(router)
	storepackagehandler.New(db).WithOffice(papers).RegisterRoutes(router)
	shopAPI.RegisterRoutes(router)
	operator := identity.Principal{Kind: identity.ActorHuman, Subject: "test-owner", Verified: true, Scopes: []string{authz.ReadCapability, authz.WriteCapability}}
	dist := os.Getenv("NASHIRA_BROWSER_DIST")
	if dist == "" {
		dist = "../../ui/dist"
	}
	static := http.FileServer(http.Dir(dist))
	live := os.Getenv("NASHIRA_BROWSER_LIVE_LINUX") == "1"
	if live && os.Getenv("NASHIRA_BROWSER_DEPLOY") == "" {
		t.Fatal("live Linux requires a deployment viewport")
	}
	browserKey := uuid.NewString()
	t.Setenv("NASHIRA_BROWSER_KEY", browserKey)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if live && (r.Header.Get("X-Browser-Test") != browserKey || (r.Method != "GET" && r.URL.Path != "/api/v1/builds" && r.URL.Path != "/vrooli.deployment_manager.v1.profiles.ProfilesService/ListProfiles")) {
			http.Error(w, "private browser only", 403)
			return
		}
		if r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasPrefix(r.URL.Path, "/public/") {
			static.ServeHTTP(w, r)
			return
		}
		if r.Method != "GET" && r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			http.Error(w, "same origin only", 403)
			return
		}
		// This private test server models two verified workspace members.
		principal := operator
		if r.Header.Get("X-Test-Device-Observer") == "second" {
			principal.Subject = "test-observer"
		}
		router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
	}))
	defer server.Close()
	cmd := exec.CommandContext(t.Context(), "python3", "../../test/street_browser.py", server.URL, out)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	rows, err := repo.List(t.Context())
	want := 2
	if live {
		want = 0
	} else if os.Getenv("NASHIRA_BROWSER_DEPLOY") != "" {
		want = 1
		if len(rows) != 1 || rows[0].ID != "profile-system-monitor-plugin" {
			t.Fatal("expected only the selected private plugin profile")
		}
	}
	if os.Getenv("NASHIRA_BROWSER_SETUP") != "" {
		want = 3
		for id, scenario := range map[string]string{"profile-web-console-desktop": "web-console", "profile-landing-page-business-suite-cloud": "landing-page-business-suite", "profile-system-monitor-plugin": "system-monitor"} {
			saved, e := repo.Get(t.Context(), id)
			if e != nil || saved == nil || saved.Scenario != scenario || saved.Version != 1 {
				t.Fatalf("setup %s: %+v %v", id, saved, e)
			}
		}
	}
	if os.Getenv("NASHIRA_BROWSER_REVIEW") != "" || os.Getenv("NASHIRA_BROWSER_PLUGIN") != "" {
		want = 1
	}
	if os.Getenv("NASHIRA_BROWSER_SCALE") != "" {
		want = 40
	}
	if err != nil || len(rows) != want {
		t.Fatalf("wanted %d persisted app profiles, got %d: %v", want, len(rows), err)
	}
}

// Use the catalog's real names and icons, with isolated receipts for the
// two most crowded shops. No provider or publisher credentials are used.
func seedPortfolio(t *testing.T, repo *profiles.SQLRepository, api *shophandler.Handler) {
	t.Helper()
	apps, err := shops.AvailableApps()
	if err != nil || len(apps) < 40 {
		t.Fatalf("need 40 apps: %v", err)
	}
	for i, app := range apps[:40] {
		p := profiles.Profile{ID: app.ID, Scenario: app.ID, Name: app.Name, Tiers: []int{2}, Settings: map[string]any{"opening_shops": []string{"website"}}}
		if _, err := repo.Create(t.Context(), &p); err != nil {
			t.Fatal(err)
		}
		for _, shop := range api.Catalog {
			if shop.ID != "ios" && shop.ID != "website" {
				continue
			}
			count := 22
			if shop.ID != "website" {
				count = 23
			}
			if i >= count {
				continue
			}
			platform := "linux"
			if len(shop.Accepts) == 1 {
				platform = shop.Accepts[0]
			}
			q := ramp.ShopRequest{Key: shop.ID + "-" + app.ID, App: app.ID, Profile: p.ID, Shop: shop.ID, Action: "observe", Platform: platform, Channel: "stable", Digest: streetDigest, Version: "1.2.0"}
			if _, err := api.Ledger.Call(t.Context(), q, recordedDestination("open")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Exercise a damaged desktop source without touching the installed app.
func withRejectedDesktopIcon(t *testing.T) func(string) listing.Artwork {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "platforms/electron/assets")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(path, "icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	tile := image.NewRGBA(image.Rect(0, 0, 512, 512))
	draw.Draw(tile, tile.Bounds(), image.NewUniform(color.Gray{Y: 128}), image.Point{}, draw.Src)
	if err := png.Encode(f, tile); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	const web = "ui/public/public/icon-512.png"
	data, err := os.ReadFile(filepath.Join("../../../nutrition-planner", web))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, web)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, web), data, 0600); err != nil {
		t.Fatal(err)
	}
	return func(app string) listing.Artwork {
		if app == "nutrition-planner" {
			return listing.ReadArtwork(root)
		}
		return listing.ScenarioArtwork(app)
	}
}
