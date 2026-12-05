package main

import (
	"context"
	"log"

	"github.com/vrooli/api-core/lpbsidentity"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// gatewayCreditCallerAuthorization returns a process-owned LPBS caller token
// source. Missing authority or credential setup disables only Vrooli-credit
// inference; local and own-key routes remain available.
func gatewayCreditCallerAuthorization() func(context.Context) (string, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		log.Printf("LPBS credit caller identity unavailable: credential authority: %v", err)
		return nil
	}
	identity, err := credentialauthority.ParseIdentity(lpbsidentity.GatewayCreditInference.CredentialIdentity("device-control"))
	if err != nil {
		log.Printf("LPBS credit caller identity unavailable: credential identity: %v", err)
		return nil
	}
	tokens := lpbsidentity.GatewayCreditInference.NewTokens("device-control", func(context.Context) (string, error) {
		return authority.Require(identity, "credential")
	})
	return tokens.Token
}
