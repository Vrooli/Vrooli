package main

import (
	"fmt"
	"os"

	"github.com/vrooli/vrooli/resources/internal/aiproviderapp"
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

func providerConfig() aiproviderapp.Config {
	return aiproviderapp.Config{
		Name:               "prose",
		DisplayName:        "Prose",
		Version:            "0.1.0",
		APIBaseEnv:         "PROSE_API_BASE",
		APIBaseDefault:     "https://api.slashy.com/v1",
		APIKeyEnv:          "PROSE_API_KEY",
		DefaultRoleEnv:     "PROSE_DEFAULT_ROLE",
		DefaultRole:        "write.human",
		CredentialIdentity: "vrooli/prose",
		CredentialField:    "api-key",
		PolicyEnv:          "PROSE_MODEL_POLICY_PATH",
		PolicySourceEnv:    "PROSE_CLI_SOURCE_ROOT",
	}
}

func main() {
	app, err := aiproviderapp.New(providerConfig(), buildFingerprint, buildTimestamp, buildSourceRoot)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if err := app.CLI.Run(os.Args[1:]); err != nil {
		aiproviderapp.HandleProviderError(err)
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
