package main

import (
	"context"
	"errors"
	"strings"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

type credentialAuthority interface {
	Recheck()
	ActiveReferenceVersion(credentialauthority.Identity, string) (string, error)
	ReadActiveExpected(credentialauthority.Identity, string, string) (string, string, error)
	PutCandidate(credentialauthority.Identity, string, string) (credentialauthority.CandidateRef, error)
	ActivateCandidate(credentialauthority.CandidateRef) error
	Status(credentialauthority.Identity, string) credentialauthority.Status
	Delete(credentialauthority.Identity, string) error
	DeleteExpected(credentialauthority.Identity, string, string) error
	Availability() error
}

type authorityCredentialStore struct {
	authority func() (credentialAuthority, error)
}

func (s authorityCredentialStore) get(ctx context.Context) (credentialAuthority, error) {
	if ctx == nil {
		return nil, errors.New("credential authority context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.authority != nil {
		authority, err := s.authority()
		if err != nil {
			return nil, err
		}
		authority.Recheck()
		return authority, nil
	}
	authority, err := credentialauthority.Default()
	if err == nil {
		authority.Recheck()
	}
	return authority, err
}

func (s authorityCredentialStore) Provision(ctx context.Context, request CredentialProvisionRequest) error {
	authority, err := s.get(ctx)
	if err != nil {
		return err
	}
	identity, err := credentialauthority.ParseIdentity(request.Identity)
	if err != nil {
		return err
	}
	value := strings.TrimSpace(request.Value)
	if value == "" {
		return errors.New("credential value is required")
	}
	candidate, err := authority.PutCandidate(identity, request.Field, value)
	if err != nil {
		return err
	}
	err = authority.ActivateCandidate(candidate)
	if errors.Is(err, credentialauthority.ErrCandidateCleanupPending) {
		return nil
	}
	return err
}

func (s authorityCredentialStore) Status(ctx context.Context, rawIdentity, field string) (CredentialStatus, error) {
	authority, err := s.get(ctx)
	if err != nil {
		return CredentialStatus{}, err
	}
	identity, err := credentialauthority.ParseIdentity(rawIdentity)
	if err != nil {
		return CredentialStatus{}, err
	}
	if strings.TrimSpace(field) == "" {
		field = "value"
	}
	status := authority.Status(identity, field)
	return CredentialStatus{Configured: status.Configured, ProviderState: string(status.ProviderState), Version: status.Version}, nil
}

func (s authorityCredentialStore) Delete(ctx context.Context, rawIdentity, field string) error {
	authority, err := s.get(ctx)
	if err != nil {
		return err
	}
	identity, err := credentialauthority.ParseIdentity(rawIdentity)
	if err != nil {
		return err
	}
	if strings.TrimSpace(field) == "" {
		field = "value"
	}
	return authority.Delete(identity, field)
}

func (s authorityCredentialStore) DeleteExpected(ctx context.Context, rawIdentity, field, version string) error {
	authority, err := s.get(ctx)
	if err != nil {
		return err
	}
	identity, err := credentialauthority.ParseIdentity(rawIdentity)
	if err != nil {
		return err
	}
	if err = authority.Availability(); err != nil {
		return err
	}
	return authority.DeleteExpected(identity, field, version)
}

// readKey is private to explicit owner operations. Read only the version
// previously observed for this owner's connection.
func (s authorityCredentialStore) readKey(ctx context.Context, ref, version string) (string, error) {
	a, err := s.get(ctx)
	if err != nil {
		return "", err
	}
	if version == "" {
		return "", errors.New("version-bound key read unavailable")
	}
	identity, err := credentialauthority.ParseIdentity(ref)
	if err != nil {
		return "", err
	}
	value, _, err := a.ReadActiveExpected(identity, credentialField, version)
	return value, err
}

// activeReferenceVersion is deliberately separate from Status, which checks
// that a value exists and may therefore have to read the active credential.
func (s authorityCredentialStore) activeReferenceVersion(ctx context.Context, ref, field string) (string, error) {
	authority, err := s.get(ctx)
	if err != nil {
		return "", err
	}
	id, err := credentialauthority.ParseIdentity(ref)
	if err != nil {
		return "", err
	}
	return authority.ActiveReferenceVersion(id, field)
}
