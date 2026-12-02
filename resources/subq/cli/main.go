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
		Name:               "subq",
		DisplayName:        "SubQ",
		Version:            "0.1.0",
		APIBaseEnv:         "SUBQ_API_BASE",
		APIBaseDefault:     "https://api.subq.ai/v1",
		APIKeyEnv:          "SUBQ_API_KEY",
		DefaultRoleEnv:     "SUBQ_DEFAULT_ROLE",
		DefaultRole:        "chat.default",
		CredentialIdentity: "vrooli/subq",
		CredentialField:    "api-key",
		PolicyEnv:          "SUBQ_MODEL_POLICY_PATH",
		PolicySourceEnv:    "SUBQ_CLI_SOURCE_ROOT",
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
