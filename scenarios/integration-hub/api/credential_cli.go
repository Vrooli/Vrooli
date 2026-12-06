package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// The control-plane command owns the secure backend. Values travel only on
// stdin and are never included in argv, durable state, or structured logs.
type cliCredentialStore struct{}

func (cliCredentialStore) Provision(ctx context.Context, request CredentialProvisionRequest) error {
	command := exec.CommandContext(ctx, "vrooli", "credentials", "provision", "--identity", request.Identity, "--field", request.Field)
	command.Stdin = bytes.NewBufferString(request.Value)
	if _, err := command.Output(); err != nil {
		return fmt.Errorf("credential authority provision failed: %w", err)
	}
	return nil
}

// DeleteExpected makes Gmail cleanup safe against concurrent credential
// rotation and can be repeated after an interrupted backend deletion.
func (cliCredentialStore) DeleteExpected(ctx context.Context, rawIdentity, field, version string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	identity, err := credentialauthority.ParseIdentity(rawIdentity)
	if err != nil {
		return err
	}
	authority, err := credentialauthority.Default()
	if err != nil || authority == nil {
		return fmt.Errorf("credential authority unavailable")
	}
	if err = authority.Availability(); err != nil {
		return err
	}
	return authority.DeleteExpected(identity, field, version)
}

func (cliCredentialStore) Status(ctx context.Context, identity, field string) (CredentialStatus, error) {
	command := exec.CommandContext(ctx, "vrooli", "credentials", "status", "--identity", identity, "--field", field, "--format", "json")
	output, err := command.Output()
	if err != nil {
		return CredentialStatus{}, fmt.Errorf("credential authority status failed: %w", err)
	}
	var status CredentialStatus
	if err := json.Unmarshal(output, &status); err != nil {
		return CredentialStatus{}, fmt.Errorf("decode credential authority status: %w", err)
	}
	return status, nil
}

func (cliCredentialStore) Delete(ctx context.Context, identity, field string) error {
	command := exec.CommandContext(ctx, "vrooli", "credentials", "delete", "--identity", identity, "--field", field, "--yes")
	if err := command.Run(); err != nil {
		return fmt.Errorf("credential authority delete failed: %w", err)
	}
	return nil
}
