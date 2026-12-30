package permissionowners

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/identity"
	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/permissions"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/safeguardpermissions"
)

func Host() hostdomain.Service {
	return hostdomain.Service{
		ListRequirementsFn: hostcheck.List,
		PatchSafeguardConfigFn: func(ctx context.Context, target, name, key string, value any) error {
			if target != "local" {
				return errors.New("host safeguards are available only on the local host control plane")
			}
			return patchHostSafeguardConfig(ctx, name, key, value)
		},
		SetNotificationRecipient: func(ctx context.Context, target string, subject string) error {
			if target != "local" {
				return errors.New("notification recipient can only be changed on the local operator-state owner")
			}
			return patchNotificationRecipient(ctx, subject)
		},
		ListCatalogFn:       hostCatalogList,
		PortableCatalogFn:   portableCatalog,
		PortableSupportedFn: portableSupported,
		PortableInspectFn:   portableInspect,
		PortablePlanFn:      portablePlan,
		PortableApplyFn:     portableApply,
		AccountToolReviewFn: accountToolReview,
		AccountToolApplyFn:  accountToolApply,
	}
}

func hostSafeguardPermissionInventory(ctx context.Context) ([]safeguardpermissions.Safeguard, error) {
	_, safeguards, err := hostcheck.List(ctx, "local")
	if err != nil {
		return nil, err
	}
	result := make([]safeguardpermissions.Safeguard, 0, len(safeguards))
	for _, item := range safeguards {
		schema, err := json.Marshal(item.ConfigSchema)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(schema)
		secretFields := hostcheck.SecretFields(item.ConfigSchema)
		configFields := hostcheck.ConfigFields(item.ConfigSchema)
		result = append(result, safeguardpermissions.Safeguard{Name: item.Name, SchemaDigest: hex.EncodeToString(digest[:]), ConfigSchema: item.ConfigSchema, ConfigFields: configFields, SecretFields: secretFields})
	}
	return result, nil
}

func patchHostSafeguardConfig(ctx context.Context, name, key string, value any) error {
	return writeHostSafeguardPermission(ctx, "local", name, map[string]any{"config_key": key, "value": value})
}

func writeHostSafeguardPermission(ctx context.Context, target, name string, value any) error {
	if strings.TrimSpace(target) != "local" {
		return errors.New("host safeguards are available only on the local host control plane")
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() {
		return errors.New("verified human operator required")
	}
	service := Service()
	registry, err := service.PermissionRegistry()
	if err != nil {
		return err
	}
	id := safeguardpermissions.PermissionID(name)
	read, err := registry.Read(ctx, id, permissions.ReadRequest{ActorID: principal.Subject, Owner: safeguardpermissions.Owner})
	if err != nil {
		return err
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	requestIDBytes := make([]byte, 16)
	if _, err := rand.Read(requestIDBytes); err != nil {
		return err
	}
	requestID := hex.EncodeToString(requestIDBytes)
	_, err = registry.Write(ctx, id, permissions.WriteRequest{ActorID: principal.Subject, Owner: safeguardpermissions.Owner, ExpectedRevision: read.Revision, IdempotencyKey: requestID, Value: payload})
	return err
}

func patchNotificationRecipient(ctx context.Context, subject string) error {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return errors.New("notification recipient subject is required")
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() || !principal.IsVerified() || principal.Subject == "" {
		return errors.New("verified human operator required to set notification recipient")
	}
	registry, err := Service().PermissionRegistry()
	if err != nil {
		return err
	}
	const permissionID = "onboarding/operator-state"
	read, err := registry.Read(ctx, permissionID, permissions.ReadRequest{ActorID: principal.Subject, Owner: "vrooli-onboarding"})
	if err != nil {
		return err
	}
	if read.PermissionID != permissionID || read.Owner != "vrooli-onboarding" || read.Revision == "" || read.Target != (permissions.TargetBinding{}) {
		return errors.New("operator-state permission returned a mismatched or incomplete source binding")
	}
	value, err := json.Marshal(map[string]any{
		"state":       map[string]any{"notifications": map[string]any{"recipient": subject}},
		"update_mask": []string{"notifications.recipient"},
	})
	if err != nil {
		return err
	}
	requestID := make([]byte, 16)
	if _, err := rand.Read(requestID); err != nil {
		return fmt.Errorf("create notification recipient request id: %w", err)
	}
	idempotencyKey := "host-notification-recipient:" + hex.EncodeToString(requestID)
	receipt, err := registry.Write(ctx, permissionID, permissions.WriteRequest{
		ActorID: principal.Subject, Owner: "vrooli-onboarding", ExpectedRevision: read.Revision,
		IdempotencyKey: idempotencyKey, Value: value,
	})
	if err != nil {
		return err
	}
	if receipt.PermissionID != permissionID || receipt.Owner != "vrooli-onboarding" || receipt.ActorID != principal.Subject ||
		receipt.ExpectedRevision != read.Revision || receipt.ResultRevision == "" || receipt.IdempotencyKey != idempotencyKey || receipt.Outcome == "" {
		return errors.New("notification recipient write returned a mismatched or incomplete owner receipt")
	}
	return nil
}
