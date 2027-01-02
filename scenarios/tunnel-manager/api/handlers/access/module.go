package access

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	internalaccess "tunnel-manager/internal/access"
	"tunnel-manager/internal/authz"
	internalconfig "tunnel-manager/internal/config"
	"tunnel-manager/internal/exposure"
	"tunnel-manager/internal/httpc"
	"tunnel-manager/internal/logging"
	"tunnel-manager/internal/manifest"
	"tunnel-manager/internal/module"

	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access/access_v1connect"
)

// Domain is the access domain wired up: its service, and the watcher that
// makes its rounds.
type Domain struct {
	Service internalaccess.Service
	Watcher *internalaccess.Watcher
	// Healthy says what is wrong with the published addresses.
	Healthy func(context.Context) error
}

// guard is the access domain as the config domain sees it.
type guard struct {
	closedAndRefused
	watcher *internalaccess.Watcher
}

type closedAndRefused interface {
	Closed(ctx context.Context) (map[string]string, error)
	Refuse(ctx context.Context, hosts []string, allowPublic bool) (map[string]string, error)
}

func (g guard) Changed() { g.watcher.Changed() }

// NewProduction wires the access domain to the manifest, to the tunnel, and to
// the same stored Cloudflare credential the config domain uses, and hands the
// config domain its guard.
func NewProduction(db database.SQLExecutor, clk schedule.Clock, routes manifest.Reader, cfg internalconfig.Service, logger *log.Logger) (Domain, error) {
	return newDomain(db, clk, routes, cfg, logger,
		internalaccess.NewCloudflare(internalaccess.CloudflareOptions{
			Doer:        &http.Client{Timeout: 15 * time.Second},
			Credentials: storedCredentials,
			TeamOrigin:  os.Getenv("VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN"),
		}),
		internalaccess.NewStranger(internalaccess.StrangerOptions{}),
		internalaccess.NewLocal(5*time.Second),
	)
}

func newDomain(db database.SQLExecutor, clk schedule.Clock, routes manifest.Reader, cfg internalconfig.Service, logger *log.Logger, setup internalaccess.Keeper, stranger *internalaccess.Stranger, local httpc.Doer) (Domain, error) {
	tunnel, ok := cfg.(internalconfig.Guarded)
	if !ok {
		return Domain{}, errors.New("the config service takes no access guard, so nothing would check a new address")
	}
	logger = logging.DefaultLogger(logger)
	svc := internalaccess.NewService(internalaccess.Deps{
		Addresses: addressBook{routes: routes, config: cfg, logger: logger},
		Setup:     setup, Stranger: stranger, Local: local,
		Store: internalaccess.NewStore(db),
		GrantEvents: func(ctx context.Context, limit int) ([]internalaccess.Event, error) {
			changes, err := exposure.RecentActivity(ctx, db, limit)
			if err != nil {
				return nil, err
			}
			events := make([]internalaccess.Event, len(changes))
			for i, c := range changes {
				// A lease identifies an app, not a historical hostname.
				events[i] = internalaccess.Event{At: c.At, Text: c.Scenario + " · " + c.Change}
			}
			return events, nil
		},
		Tunnel: tunnel,
		Clock:  clk,
	})
	watcher := internalaccess.NewWatcher(internalaccess.WatcherConfig{Service: svc, Notifier: newHubNotifier(), Logger: logger})
	tunnel.SetAccessGuard(guard{closedAndRefused: svc, watcher: watcher})
	return Domain{Service: svc, Watcher: watcher, Healthy: svc.Healthy}, nil
}

// Schema returns the access domain's tables.
func Schema() string { return internalaccess.Schema() }

func storedCredentials(ctx context.Context) (internalaccess.Credentials, error) {
	store, err := internalconfig.NewCloudflareCredentialStore(internalconfig.CredentialStoreOptions{})
	if err != nil {
		return internalaccess.Credentials{}, err
	}
	cf, err := store.Resolve(ctx)
	if err != nil {
		return internalaccess.Credentials{}, err
	}
	return internalaccess.Credentials{Token: cf.APIToken, AccountID: cf.AccountID}, nil
}

// Module returns the access domain's contribution to the API.
func (d Domain) Module(logger *log.Logger) module.Module {
	path, handler := accessconnect.NewAccessServiceHandler(NewConnectHandler(Deps{
		Service: d.Service, Logger: logger, Authorizer: authz.FromEnv(), Changed: d.Watcher.Changed,
	}))
	return module.Module{
		Name: "access",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
		},
		Endpoints: Endpoints,
	}
}

// Endpoints describes the module's public surface.
var Endpoints = []module.EndpointDescriptor{
	{
		ID:          "access_audit",
		Path:        accessconnect.AccessServiceAuditAccessProcedure,
		Method:      "POST",
		Summary:     "Check that every published address asks for the sign-in",
		Description: "Judges the Cloudflare Access applications and policies that apply to each address, asks each published address from outside like a stranger, compares the answer with the app's own, and says per address whether it asks for the sign-in, is open to everyone or to some, or is not known. Reads only.",
		Category:    "access",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{}},
		Response: &module.Schema{
			Type: "object",
			Properties: map[string]string{
				"checked_at":         "google.protobuf.Timestamp",
				"findings":           "array<AddressFinding> (open first)",
				"asks_count":         "int32 (published addresses that ask)",
				"open_count":         "int32 (published addresses that are open)",
				"not_known_count":    "int32 (published addresses it could not be established for)",
				"would_open_count":   "int32 (switched-off routes that would be open)",
				"open_to_some_count": "int32 (published addresses open to some networks, countries or devices)",
			},
		},
		Errors: []module.ErrorDesc{
			{Status: 500, Code: "internal", Description: "Manifest read failure"},
		},
		Examples: []module.Example{
			{Name: "Audit access", Curl: "curl http://localhost:${API_PORT}/vrooli.tunnel_manager.v1.access.AccessService/AuditAccess -H 'Content-Type: application/json' -d '{}'"},
		},
	},
	{
		ID:          "access_repair",
		Path:        accessconnect.AccessServiceRepairAccessProcedure,
		Method:      "POST",
		Summary:     "Close proven open doors",
		Description: "Takes the smallest step that makes a proven open address ask for the sign-in again.",
		Category:    "access",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"dry_run": "bool", "hostname": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"steps": "array<RepairStep>", "audit": "AuditAccessResponse"}},
		Errors: []module.ErrorDesc{
			{Status: 403, Code: "permission_denied", Description: "It can open an address, and the caller isn't a person"},
			{Status: 404, Code: "not_found", Description: "No such address or saved application"},
			{Status: 412, Code: "failed_precondition", Description: "It would open an address that isn't declared public"},
		},
	},
	{
		ID:          "access_restore",
		Path:        accessconnect.AccessServiceRestoreAccessProcedure,
		Method:      "POST",
		Summary:     "Put a saved Access application back",
		Description: "Restores a saved application with its policies.",
		Category:    "access",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"saved_id": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"saved": "SavedApplication", "finding": "AddressFinding"}},
		Errors: []module.ErrorDesc{
			{Status: 403, Code: "permission_denied", Description: "It can open an address, and the caller isn't a person"},
			{Status: 404, Code: "not_found", Description: "No such address or saved application"},
			{Status: 412, Code: "failed_precondition", Description: "It would open an address that isn't declared public"},
		},
	},
	{
		ID:          "access_declare_public",
		Path:        accessconnect.AccessServiceDeclarePublicProcedure,
		Method:      "POST",
		Summary:     "Declare a whole address public",
		Description: "Records a person's decision, with its reason, that an address is meant for everyone.",
		Category:    "access",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"hostname": "string", "open_to_everyone": "bool", "reason": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"declaration": "PublicDeclaration"}},
		Errors: []module.ErrorDesc{
			{Status: 403, Code: "permission_denied", Description: "It can open an address, and the caller isn't a person"},
			{Status: 404, Code: "not_found", Description: "No such address or saved application"},
			{Status: 412, Code: "failed_precondition", Description: "It would open an address that isn't declared public"},
		},
	},
	{
		ID:          "access_history",
		Path:        accessconnect.AccessServiceGetAccessHistoryProcedure,
		Method:      "POST",
		Summary:     "Read what the access check found and did",
		Description: "Returns the last look, saved applications, closed addresses and events.",
		Category:    "access",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"limit": "int32"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"last_audit": "AuditAccessResponse", "saved": "array<SavedApplication>", "closed": "array<Closure>", "events": "array<AccessEvent>", "declared_public": "array<PublicDeclaration>"}},
		Errors: []module.ErrorDesc{
			{Status: 403, Code: "permission_denied", Description: "It can open an address, and the caller isn't a person"},
			{Status: 404, Code: "not_found", Description: "No such address or saved application"},
			{Status: 412, Code: "failed_precondition", Description: "It would open an address that isn't declared public"},
		},
	},
}
