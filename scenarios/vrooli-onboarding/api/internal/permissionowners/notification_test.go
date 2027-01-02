package permissionowners

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

func TestNotificationRecipientUsesRegistryCASAndReceipt(t *testing.T) {
	previousPath, previousRoots := installation.SettingsPath, installation.StateRoots
	statePath := filepath.Join(t.TempDir(), "operator-state.json")
	installation.SettingsPath = func() (string, error) { return statePath, nil }
	installation.StateRoots = nil
	t.Cleanup(func() { installation.SettingsPath, installation.StateRoots = previousPath, previousRoots })

	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorHuman, Subject: "operator-notify", Verified: true,
		Scopes: []string{"vrooli-onboarding:read", "vrooli-onboarding:write"},
	})
	if err := patchNotificationRecipient(ctx, "  operator@example.test  "); err != nil {
		t.Fatalf("patch recipient: %v", err)
	}
	doc, err := installation.SettingsStore().Load(context.Background())
	if err != nil {
		t.Fatalf("load owner state: %v", err)
	}
	if doc.Notifications == nil || doc.Notifications.Recipient != "operator@example.test" {
		t.Fatalf("notification recipient = %+v", doc.Notifications)
	}
	if len(doc.PermissionReceipts) != 1 {
		t.Fatalf("permission receipts = %+v, want one durable registry receipt", doc.PermissionReceipts)
	}
	for _, receipt := range doc.PermissionReceipts {
		if receipt.Owner != "vrooli-onboarding" || receipt.PermissionID != "onboarding/operator-state" ||
			receipt.ActorID != "operator-notify" || receipt.ExpectedRevision == "" || receipt.ResultRevision == "" ||
			receipt.RequestID == "" || receipt.RequestDigest == "" || receipt.Outcome == "" {
			t.Fatalf("recipient receipt does not bind source, actor and operation: %+v", receipt)
		}
	}
}
