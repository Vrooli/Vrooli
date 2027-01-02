package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/vrooli/api-core/database"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const generatedCredentialBytes = 32

// makeGeneratedCredentials stores the two secrets no person could know, on a
// computer that has none yet. A stored value is never replaced, and a book that
// already holds signed mandates never gets a new signing key. supplied holds
// the values the environment already provides.
func makeGeneratedCredentials(authority *credentialauthority.Authority, db *database.RoutedDB, supplied map[string]bool) error {
	identity, err := credentialauthority.ParseIdentity("vrooli/treasury")
	if err != nil {
		return err
	}
	mint := func() (string, error) { return credentialauthority.RandomBase64(generatedCredentialBytes) }
	var failures []error
	for field, witness := range map[string]credentialauthority.Witness{
		"operator-token":      nil,
		"mandate-signing-key": signedMandates{db},
	} {
		if supplied[field] {
			continue
		}
		_, err := authority.ResolveOrMint(identity, field, witness, mint)
		var refused *credentialauthority.MintRefusedError
		switch {
		case errors.As(err, &refused):
			failures = append(failures, fmt.Errorf("mandates here were signed with an older %s that this computer does not have, so no new one was made; restore it from your recovery bundle", field))
		case err != nil:
			failures = append(failures, fmt.Errorf("%s: %w", field, err))
		}
	}
	return errors.Join(failures...)
}

// suppliedCredentials names the secrets the environment already provides.
func suppliedCredentials(getenv func(string) string) map[string]bool {
	set := func(name string) bool { return strings.TrimSpace(getenv(name)) != "" }
	return map[string]bool{
		"operator-token":      set("TREASURY_OPERATOR_TOKEN") || set("API_TOKEN"),
		"mandate-signing-key": set("TREASURY_MANDATE_SIGNING_KEY"),
	}
}

// signedMandates is the history of the signing key: the signatures themselves.
type signedMandates struct{ db *database.RoutedDB }

func (s signedMandates) Minted(credentialauthority.Identity, string) (bool, error) {
	var signed bool
	err := s.db.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM mandates)`).Scan(&signed)
	return signed, err
}

func (signedMandates) RecordMint(credentialauthority.Identity, string) error { return nil }
