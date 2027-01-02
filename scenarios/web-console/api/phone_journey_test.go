package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access/access_v1connect"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
)

// The recording harness supplies an isolated TestGrantJourney process.
// Keep the fixture principal private to stdin. No HTTP listener accepts a
// caller identity, and no desktop credentials or discovery are used.
func TestPhoneJourneyBridge(t *testing.T) {
	base := os.Getenv("TEST_GRANT_JOURNEY_URL")
	if base == "" {
		t.Skip("requires the isolated grant journey")
	}
	if !regexp.MustCompile(`^http://127\.0\.0\.1:[0-9]+$`).MatchString(base) {
		t.Fatal("expected local fixture")
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("APP_DATA_DIR", t.TempDir())
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	routes := routesconnect.NewRoutesServiceClient(client, base)
	apps, err := routes.ListRoutes(t.Context(), connect.NewRequest(&routesv1.ListRoutesRequest{IncludeAvailableApps: true}))
	if err != nil {
		t.Fatal(err)
	}
	if len(apps.Msg.Routes) != 0 || len(apps.Msg.AvailableApps) != 1 || apps.Msg.AvailableApps[0].Scenario != "web-console" {
		t.Fatal("expected fresh console fixture")
	}
	port := apps.Msg.AvailableApps[0].LocalPort
	off := false
	_, err = routes.CreateRoute(t.Context(), connect.NewRequest(&routesv1.CreateRouteRequest{Scenario: "web-console", Subdomain: "web-console", LocalPort: port - 1, Enabled: &off, Tier: routesv1.Tier_TIER_LEASED, PublicExposure: routesv1.PublicExposure_PUBLIC_EXPOSURE_DISABLED}))
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{}
	grants := exposureconnect.NewExposureServiceClient(client, base)
	cfg := configconnect.NewConfigServiceClient(client, base)
	audit := accessconnect.NewAccessServiceClient(client, base)
	input := bufio.NewScanner(os.Stdin)
	for input.Scan() {
		method, body, _ := strings.Cut(input.Text(), " ")
		r := httptest.NewRequest(method, "/api/v1/phone-access", strings.NewReader(body))
		w := httptest.NewRecorder()
		server.servePhoneAccess(w, r, "local-fixture", "http://localhost:21240", grants, cfg, routes, audit, func(context.Context) (int, error) { return int(port), nil })
		fmt.Println("PHONE", w.Code, strings.TrimSpace(w.Body.String()))
	}
	if err := input.Err(); err != nil {
		t.Fatal(err)
	}
}
