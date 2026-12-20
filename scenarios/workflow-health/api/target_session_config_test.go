package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

func TestRetiredTargetSessionConfigGivesGuidanceWithoutLoggingValue(t *testing.T) {
	const name = "WORKFLOW_HEALTH_TARGET_LOCAL_SESSION_TOKEN_FILE"
	const path = "/private-fixture/never-print-this"
	t.Setenv(name, path)
	var logs bytes.Buffer
	logger := log.New(&logs, "", 0)
	retireTargetSessionConfig(logger)
	if _, present := os.LookupEnv(name); present {
		t.Fatal("retired setting would reach child processes")
	}
	if strings.Contains(logs.String(), path) || !strings.Contains(logs.String(), name) || !strings.Contains(logs.String(), "Remove this setting") {
		t.Fatal("expected migration guidance without the setting value")
	}
	logs.Reset()
	retireTargetSessionConfig(logger)
	if logs.Len() != 0 {
		t.Fatal("an unconfigured owner should have no migration warnings")
	}
}
