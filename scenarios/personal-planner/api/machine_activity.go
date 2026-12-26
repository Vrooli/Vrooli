package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/schedule"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"

	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

// The shared Vrooli Events webhook credential: every subscriber resolves the
// same identity and field, so signatures verify with no environment setup.
const (
	eventsWebhookIdentity = "vrooli/vrooli-events"
	eventsWebhookField    = "agent-manager-webhook-secret"
)

// startMachineActivity mounts the live machine activity feed. Vrooli Events
// delivers every source's "*.activity.v1" events to the returned handler,
// which records them in the installation owner's workspace. Without a webhook
// secret the feed stays off (nil handler) and Planner works as before.
func startMachineActivity(ctx context.Context, workspaces *workspaceaccess.Store, clock schedule.Clock, logger *log.Logger,
	getenv func(string) string, resolveSecret func() (string, error)) (http.Handler, func()) {
	port := strings.TrimSpace(getenv("API_PORT"))
	if port == "" && strings.TrimSpace(getenv("VROOLI_EVENTS_WEBHOOK_SECRET")) == "" {
		// No listener to deliver to (an embedded or test runtime) and no
		// explicit secret: leave the feed off without touching credentials.
		return nil, func() {}
	}
	secret, err := resolveSecret()
	if err != nil || strings.TrimSpace(secret) == "" {
		logger.Printf("machine activity feed is off: the Vrooli Events webhook secret is unavailable: %v", err)
		return nil, func() {}
	}
	bindings, err := plannerOwnerBindings(getenv)
	if err != nil {
		logger.Printf("machine activity feed is off: owner bindings are unreadable: %v", err)
		return nil, func() {}
	}
	receiver := &sourceintakeH.ActivityReceiver{
		Secret: func() string { return secret }, Workspaces: workspaces,
		OwnerKey: workspaceaccess.InstallationOwnerKey(bindings), Clock: clock, Logger: logger,
	}
	if port == "" {
		return receiver, func() {}
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	target := "http://127.0.0.1:" + port + sourceintakeH.ActivityEventsPath
	go func() {
		defer close(done)
		eventbus.RunSubscriptionReconciler(runCtx, eventbus.SubscriptionReconcilerConfig{
			Interval: 30 * time.Second, AttemptTimeout: 10 * time.Second, Attempts: 1,
		}, func(ctx context.Context) error {
			return sourceintakeH.ReconcileActivitySubscription(ctx, getenv("VROOLI_EVENTS_API_BASE"), target)
		}, func(err error) {
			logger.Printf("machine activity subscription deferred; retry scheduled: %v", err)
		})
	}()
	return receiver, func() {
		cancel()
		<-done
	}
}

// resolveEventsWebhookSecret prefers the explicit override used by local and
// test wiring, then the shared credential (minted once if absent).
func resolveEventsWebhookSecret(getenv func(string) string) func() (string, error) {
	return func() (string, error) {
		if explicit := strings.TrimSpace(getenv("VROOLI_EVENTS_WEBHOOK_SECRET")); explicit != "" {
			return explicit, nil
		}
		identity, err := credentialauthority.ParseIdentity(eventsWebhookIdentity)
		if err != nil {
			return "", fmt.Errorf("parse Vrooli Events webhook credential identity: %w", err)
		}
		authority, err := credentialauthority.Default()
		if err != nil {
			return "", fmt.Errorf("credential authority unavailable: %w", err)
		}
		return authority.ResolveOrMint(identity, eventsWebhookField, nil, func() (string, error) {
			return credentialauthority.RandomBase64(32)
		})
	}
}

// plannerOwnerBindings reads only the installation's owner binding, never an
// identity provider configuration.
func plannerOwnerBindings(getenv func(string) string) ([]authn.OwnerBinding, error) {
	config, err := authn.FromEnvironment(ownerBindingEnvironment(getenv))
	return config.OwnerBindings, err
}

// ownerBindingEnvironment exposes only the owner-binding keys of getenv.
func ownerBindingEnvironment(getenv func(string) string) func(string) string {
	return func(key string) string {
		switch key {
		case "HOME", "VROOLI_AUTH_OWNER_BINDINGS", "VROOLI_AUTH_OWNER_BINDINGS_FILE", "VROOLI_SCENARIO", "SCENARIO_NAME":
			return getenv(key)
		}
		return ""
	}
}
