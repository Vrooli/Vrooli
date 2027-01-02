// Package keystore asks the key store of this computer. A value goes in, and comes
// out only for the one check that needs it.
package keystore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keys"
)

var DoctorCommand = func(ctx context.Context) ([]byte, error) {
	return doctorJSON(ctx)
}

var ProvisionCommand = func(ctx context.Context, logicalID, field, value string) (credentialclient.ProvisionResponse, error) {
	response, err := provision(ctx, logicalID, field, value)
	if err != nil {
		return credentialclient.ProvisionResponse{}, fmt.Errorf("credential authority rejected provisioning: %w", err)
	}
	return response, nil
}

func Provision(ctx context.Context, logicalID, field, value string) (credentialclient.ProvisionResponse, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	answer, err := ProvisionCommand(requestCtx, logicalID, field, value)
	if err == nil {
		forgetDiagnosis() // it still says that this key is missing
	}
	return answer, err
}

func Diagnose(ctx context.Context) (credentialclient.DoctorResponse, error) {
	requestCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	output, err := DoctorCommand(requestCtx)
	if err != nil {
		return credentialclient.DoctorResponse{}, err
	}
	var diagnosis credentialclient.DoctorResponse
	if err := json.Unmarshal(output, &diagnosis); err != nil {
		return credentialclient.DoctorResponse{}, fmt.Errorf("credential diagnosis returned invalid data: %w", err)
	}
	return diagnosis, nil
}

// Reveal resolves exactly one value from the local credential
// authority. It is the single value-returning credential path; authorization,
// explicit confirmation, and audit are enforced by the handler and authz
// interceptor before this runs.
func Reveal(_ context.Context, logicalID, field string) (string, error) {
	authority, err := Authority()
	if err != nil {
		return "", fmt.Errorf("open credential authority: %w", err)
	}
	identity, err := credentialauthority.ParseIdentity(strings.TrimSpace(logicalID))
	if err != nil {
		return "", fmt.Errorf("parse credential identity %q: %w", logicalID, err)
	}
	return authority.Require(identity, fieldOr(field))
}

func fieldOr(field string) string {
	field = strings.TrimSpace(field)
	if field == "" {
		return "value"
	}
	return field
}

// Store asks the credential authority. Its answers are about one address at a
// time, and only Use ever holds a value.
type Store struct{}

const keyStoreAnswers = "available"

// Refresh forgets an earlier verdict on the store, so an unlocked one is seen.
func (Store) Refresh() { Recheck() }

func (Store) Look(_ context.Context, logicalID, field string) (keys.Stored, error) {
	authority, err := Authority()
	if err != nil {
		return keys.Stored{}, err
	}
	identity, err := credentialauthority.ParseIdentity(logicalID)
	if err != nil {
		return keys.Stored{}, err
	}
	status := authority.Status(identity, field)
	if status.ProviderState != keyStoreAnswers {
		return keys.Stored{}, fmt.Errorf("the key store is %s: %s", status.ProviderState, status.ProviderDetail)
	}
	return keys.Stored{Here: status.Configured, Version: status.Version}, nil
}

func (Store) Use(ctx context.Context, logicalID, field string) (string, error) {
	return Reveal(ctx, logicalID, field)
}
