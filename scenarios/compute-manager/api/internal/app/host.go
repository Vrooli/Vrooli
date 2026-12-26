// Package app puts Compute Manager together: one small function for each
// domain, and one runner for everything that works in the background.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"

	appconfig "compute-manager/internal/config"
	"compute-manager/internal/integration"
	"compute-manager/internal/ownership"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/eventpublisher"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/api-core/operatorsession"
	"github.com/vrooli/api-core/storage"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	_ "modernc.org/sqlite"
)

const scenario = "compute-manager"

// Host is what this computer gives the app. A test brings its own.
type Host struct {
	Config      appconfig.Config
	DB          *database.RoutedDB
	Files       *filerouting.RoutedRoots
	Paths       storage.Paths
	Credentials credentialclient.Client
	Auth        authn.Config
	// Owner is the proof of the person this computer belongs to, as a whole
	// header: of their request while it is there, else of their session here.
	Owner func(context.Context) (string, error)
	// Publisher asks the person on the phone. It may be nil.
	Publisher operatordecision.Publisher
	// WebhookSecret signs the answers that come back. Empty means none can.
	WebhookSecret string
	// Resolve finds another app on this computer.
	Resolve integration.Resolve
	// Source is the folder the watcher for another computer is built from.
	Source string
}

// Open connects to this computer's own database, files and credentials.
func Open(ctx context.Context, cfg appconfig.Config) (*Host, error) {
	if err := startable(cfg); err != nil {
		return nil, err
	}
	auth, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("authentication configuration: %w", err)
	}
	// Money needs the owner's proof; the packaged app already carries it.
	auth = auth.WithOwnerSignIn("system-monitor")
	paths, err := storageRoots()
	if err != nil {
		return nil, err
	}
	authority, err := credentialauthority.Default()
	if err != nil {
		return nil, fmt.Errorf("credential authority: %w", err)
	}
	credentials, err := credentialclient.NewClient(credentialclient.ClientOptions{Authority: authority})
	if err != nil {
		return nil, fmt.Errorf("credential client: %w", err)
	}
	eventbus.UsePublisherCredentials(func(ctx context.Context, source string) (string, error) {
		return credentials.Resolve(ctx, eventpublisher.CredentialIdentity(source), eventpublisher.CredentialField)
	})
	dsn, err := storage.SQLiteDSN(storage.SQLiteConfig{Scenario: scenario, Tuning: tuning})
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	db, err := openDB(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	source, err := os.Getwd()
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Host{
		Config: cfg, DB: db, Files: filerouting.New(paths), Paths: paths, Credentials: credentials, Auth: auth, Owner: owner(cfg.BridgeToken),
		Publisher: eventbus.NewDiscoveredClient(ctx), WebhookSecret: webhookSecret(authority),
		Resolve: discovery.ResolveScenarioURLDefault, Source: source,
	}, nil
}

func storageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("storage resolver: %w", err)
	}
	id, err := storage.ScenarioNamespace(scenario)
	if err != nil {
		return storage.Paths{}, fmt.Errorf("storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: id})
}

// configured says whether a credential is stored, without reading it.
func (h *Host) configured(ctx context.Context, identity, field string) (bool, error) {
	status, err := h.Credentials.Status(ctx, identity, field)
	return status.Configured, err
}

// keys gives the accounts their stored provider keys.
type keys struct {
	*Host
	identity string
}

func (k keys) Resolve(ctx context.Context, field string) (string, error) {
	return k.Credentials.Resolve(ctx, k.identity, field)
}

func (k keys) Configured(ctx context.Context, field string) (bool, error) {
	return k.configured(ctx, k.identity, field)
}

// owner is the proof for Bridge: the person's own while their request is there,
// and their sign-in session on this computer for work in the background.
func owner(standIn string) func(context.Context) (string, error) {
	return ownerOr(operatorsession.LocalOwnerTokenProvider(), standIn)
}

func ownerOr(enrolled func(context.Context) (string, error), standIn string) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		if proof := ownership.Proof(ctx); proof != "" {
			return proof, nil
		}
		proof, err := enrolled(ctx)
		if err == nil && proof == "" && standIn != "" {
			proof = "Bearer " + standIn
		}
		return proof, err
	}
}

// tuning takes the write lock when a transaction begins. One that reads first
// and writes later is otherwise refused at once when another writes in between.
var tuning = storage.SQLiteTuning{TxLock: "immediate"}

func openDB(ctx context.Context, dsn string) (*database.RoutedDB, error) {
	return database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 8, MaxIdleConns: 8})
}
