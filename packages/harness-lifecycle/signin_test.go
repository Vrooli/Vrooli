package agentinstall

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	harnesscatalog "github.com/vrooli/cli-core/agentcatalog/harness"
)

func TestStatusOutputLimitsStreamCopies(t *testing.T) {
	var out statusOutput
	// exec copies a pipe with io.Copy, which can use ReadFrom instead of Write.
	src := io.LimitReader(strings.NewReader(strings.Repeat("x", 4097)), 4097)
	if n, err := io.Copy(&out, src); err == nil || n > 4096 {
		t.Fatalf("copied %d bytes with error %v", n, err)
	}
}

func TestSignInRejectsPartialStatus(t *testing.T) {
	const key = "VROOLI_TEST_PARTIAL_STATUS"
	if message := os.Getenv(key); message != "" {
		fmt.Fprintln(os.Stdout, message)
		fmt.Fprint(os.Stderr, strings.Repeat("x", 4096))
		if message == "Signed out" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	probe := &harnesscatalog.SignInProbe{
		Args:             []string{"-test.run=^TestSignInRejectsPartialStatus$"},
		SignedInPrefixes: []string{"Signed in"},
		SignedOutLines:   []string{"Signed out"},
	}
	for _, message := range []string{"Signed in", "Signed out"} {
		t.Setenv(key, message)
		if got := inspectSignIn(t.Context(), executable, probe); got != SignInUnknown {
			t.Errorf("oversized %q response classified as %q", message, got)
		}
	}
}

// The checks each coding agent declares must read that agent's real words.
func TestDeclaredChecksReadTheirOwnAgent(t *testing.T) {
	declared, err := harnesscatalog.Load("../..")
	if err != nil {
		t.Fatal(err)
	}
	for id, said := range map[string]struct{ in, out string }{
		"codex":  {"Logged in using ChatGPT\n", "Not logged in\n"},
		"claude": {"{\n  \"loggedIn\": true,\n  \"authMethod\": \"claude.ai\"\n}\n", "{\n  \"loggedIn\": false,\n  \"authMethod\": \"none\"\n}\n"},
	} {
		h, ok := declared.Lookup(id)
		if !ok || h.SignInProbe == nil {
			t.Fatalf("%s declares no sign-in check", id)
		}
		if got := classifySignIn(said.in, nil, h.SignInProbe); got != SignedIn {
			t.Errorf("%s signed in reads as %s", id, got)
		}
		if got := classifySignIn(said.out, errors.New("exit 1"), h.SignInProbe); got != SignedOut {
			t.Errorf("%s signed out reads as %s", id, got)
		}
	}
}

func TestSignInAsksOnlyAnInstalledAgentWithACheck(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	if state, found := SignIn(t.Context(), harnesscatalog.Descriptor{Binary: "helper"}); found || state != SignInUnknown {
		t.Fatalf("missing agent: %s %t", state, found)
	}
	if err := os.WriteFile(filepath.Join(bin, "helper"), []byte("#!/bin/sh\necho 'Hello '$1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if state, found := SignIn(t.Context(), harnesscatalog.Descriptor{Binary: "helper"}); !found || state != SignInUnknown {
		t.Fatalf("no declared check: %s %t", state, found)
	}
	probe := &harnesscatalog.SignInProbe{Args: []string{"sam"}, SignedInPrefixes: []string{"Hello sam"}}
	if state, found := SignIn(context.Background(), harnesscatalog.Descriptor{Binary: "helper", SignInProbe: probe}); !found || state != SignedIn {
		t.Fatalf("declared check: %s %t", state, found)
	}
}

func TestNativeSignInClassifiesOnlyDeclaredEvidence(t *testing.T) {
	probe := &harnesscatalog.SignInProbe{SignedInPrefixes: []string{"Logged in using "}, SignedOutLines: []string{"Not logged in"}}
	for _, tc := range []struct {
		output string
		err    error
		want   string
	}{
		{"Not logged in\n", errors.New("exit 1"), "signed_out"},
		{"Logged in using ChatGPT\n", nil, "signed_in"},
		{"Logged in using API key: sensitive-value\n", nil, "signed_in"},
		{"Not logged in\nLogged in using ChatGPT", nil, "unknown"},
		{"Logged in using ChatGPT", errors.New("failed"), "unknown"},
		{"network unavailable", errors.New("exit 1"), "unknown"},
		{"", nil, "unknown"},
	} {
		if got := classifySignIn(tc.output, tc.err, probe); got != tc.want {
			t.Errorf("state=%s want %s", got, tc.want)
		}
	}
}
