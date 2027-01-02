package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	agentbrief "github.com/vrooli/agentbrief-go"
	briefH "portal/handlers/brief"
	"portal/internal/homedevices"
	"portal/internal/modules"
	internalsearch "portal/internal/search"
	"portal/internal/server"
	internalsurfaces "portal/internal/surfaces"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	_ "modernc.org/sqlite"

	chatH "portal/handlers/chat"
	contextH "portal/handlers/contextcapture"
	healthH "portal/handlers/health"
	homedevicesH "portal/handlers/homedevices"
	integrationsH "portal/handlers/integrations"
	messageH "portal/handlers/message"
	searchH "portal/handlers/search"
	surfacesH "portal/handlers/surfaces"
	voiceH "portal/handlers/voice"
	internalagentchat "portal/internal/agentchat"
	internalbrief "portal/internal/brief"
	internalchat "portal/internal/chat"
	"portal/internal/voicesession"
)

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "portal"}) {
		return
	}
	fatal := func(message string, err error) {
		slog.Error(message, "error", err)
		os.Exit(1)
	}
	runtimeLogger := log.New(os.Stderr, "", log.LstdFlags)

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "portal",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		fatal("database connection failed", err)
	}

	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		fatal("schema initialization failed", err)
	}
	if err := internalagentchat.EnsureBriefIDColumn(context.Background(), db.Primary()); err != nil {
		fatal("agent brief attribution migration failed", err)
	}

	clk := schedule.System()
	integrationRegistry := integrationsH.NewRegistry(db, clk)
	briefService := internalbrief.NewService(internalbrief.Config{
		Repository: internalbrief.NewSQLiteRepository(db, clk),
		Hub:        agentbrief.NewSearchHubClient(nil),
		Registry:   integrationRegistry,
		Clock:      clk,
	})
	contextModule, stopContext, contextService, err := contextH.Runtime(db, clk, func() { slog.Warn("context expiry cleanup incomplete; retained for retry") }, briefService.Retain)
	if err != nil {
		fatal("context storage initialization failed", err)
	}
	chatRepo := internalchat.NewSQLiteRepository(db, clk)
	chatService := internalchat.NewService(chatRepo)
	searchService := internalsearch.NewService(internalsearch.Config{
		Chat:     chatService,
		Registry: integrationRegistry,
		Clock:    clk,
	})
	authConfig, err := authn.FromEnvironment(os.Getenv)
	if err != nil {
		fatal("authentication configuration failed", err)
	}
	voiceMode := strings.TrimSpace(os.Getenv("VROOLI_AUTH_MODE"))
	desktopSocket := internalsurfaces.DesktopOwnerSocket()
	srv := server.New(
		server.Deps{Clock: clk, Logger: runtimeLogger},
		chatH.Module(db, clk),
		briefH.Module(briefService),
		contextModule,
		healthH.Module(db, "portal-api", "1.0.0"),
		homedevicesH.Module(homedevices.Chosen),
		integrationsH.Module(integrationRegistry),
		messageH.Module(db, clk, searchService, briefService, contextService),
		searchH.Module(searchService),
		surfacesH.Module(internalsurfaces.DefaultCatalog(clk.Now, desktopSocket)),
		surfacesH.ApplicationsModule(internalsurfaces.DefaultApplications()),
		surfacesH.ApplicationPinsModule(db, clk),
		surfacesH.DeviceAppsModule(),
		surfacesH.DesktopModule(desktopSocket),
		surfacesH.OperatorModule(voiceMode),
		voiceH.Module(voiceMode, voicesession.WithCookie(authConfig, voicesession.Authenticator())),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.Register(rootMux, db)

	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(rootMux)
	if os.Getenv("PORTAL_MDNS_ADVERTISE") != "false" {
		stopDiscovery, err := internalsurfaces.StartPortalDiscovery(context.Background(), os.Getenv("UI_PORT"), os.Getenv("PORTAL_HOME_HOST"), os.Getenv("PORTAL_TLS_CERT_FILE") != "" && os.Getenv("PORTAL_TLS_KEY_FILE") != "")
		if err != nil {
			runtimeLogger.Printf("Portal LAN discovery unavailable: %v", err)
		}
		defer stopDiscovery()
	}

	if err := apiserver.Run(apiserver.Config{
		Handler:      handler,
		WriteTimeout: 40 * time.Second,
		Cleanup:      func(ctx context.Context) error { return errors.Join(stopContext(ctx), db.Close()) },
	}); err != nil {
		fatal("server error", err)
	}
}
