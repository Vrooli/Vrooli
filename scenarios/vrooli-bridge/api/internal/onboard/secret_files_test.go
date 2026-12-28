package onboard

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// With this project's own contract: nothing that can hold a secret is part of
// what another computer is sent, and ordinary work still is.
func TestASnapshotHoldsNoSecrets(t *testing.T) {
	dir := t.TempDir()
	contract, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".vrooli", "repo-contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, ".vrooli/repo-contract.json", string(contract))

	type file struct {
		name, content string
		mode          os.FileMode
		committed     bool
		sent          bool
	}
	const token = "//registry.npmjs.org/:_authToken=abc\n"
	const key = "-----BEGIN EC PRIVATE KEY-----\nabc\n"
	const cert = "-----BEGIN CERTIFICATE-----\nabc\n"
	files := []file{
		// Committed by mistake: still a secret.
		{name: "scenarios/a/api/identity-secret.key", content: "k", mode: 0o600, committed: true},
		{name: "scenarios/a/.env", content: "k", committed: true},
		{name: "scenarios/a/store.p12", content: "k", committed: true},
		{name: "scenarios/a/.vrooli/secrets.json", content: "{}", committed: true},
		{name: "scenarios/a/deploy/server.pem", content: key, committed: true},
		{name: "scenarios/b/.npmrc", content: token, committed: true},
		// Committed and public, or a declaration of what a secret is for.
		{name: "scenarios/a/res/lan_ca.pem", content: cert, committed: true, sent: true},
		{name: "scenarios/a/.env.example", content: "K=", committed: true, sent: true},
		{name: ".env-example", content: "K=", committed: true, sent: true},
		{name: "scenarios/a/.npmrc", content: "save-exact=true\n", committed: true, sent: true},
		{name: "resources/x/deployment-secrets.json", content: "{}", committed: true, sent: true},
		{name: "go.mod", content: "module x\n", committed: true, sent: true},
		// Not committed: the name is enough.
		{name: ".env", content: "k"},
		{name: "scenarios/n/server.key", content: "k"},
		{name: "scenarios/n/ca.pem", content: cert},
		{name: "scenarios/n/.env.production", content: "k"},
		{name: "scenarios/n/prod.env", content: "k"},
		{name: "scenarios/n/.npmrc", content: token},
		{name: "scenarios/n/credentials.json", content: "{}"},
		{name: "scenarios/n/token.json", content: "{}"},
		{name: "scenarios/n/client_secret_123.json", content: "{}"},
		{name: "scenarios/n/id_ed25519", content: "k"},
		// Not committed and readable by its owner only.
		{name: "scenarios/n/session", content: "k", mode: 0o600},
		{name: "scenarios/n/login.dat", content: "k", mode: 0o600},
		// Ordinary work, however it happened to be written.
		{name: "scenarios/n/main.go", content: "package main\n", mode: 0o600, sent: true},
		{name: "scenarios/n/package.json", content: "{}", mode: 0o600, sent: true},
		{name: "scenarios/n/run.sh", content: "#!/bin/sh\n", mode: 0o700, sent: true},
		{name: "scenarios/n/tool", content: "x", mode: 0o700, sent: true},
		{name: "scenarios/n/token.go", content: "package main\n", sent: true},
		{name: "scenarios/n/token-map.json", content: "{}", sent: true},
		{name: "scenarios/n/Makefile", content: "all:\n", sent: true},
	}
	var committed, others []string
	want := []string{".vrooli/repo-contract.json"}
	for _, f := range files {
		writeFile(t, dir, f.name, f.content)
		if f.mode != 0 {
			if err := os.Chmod(filepath.Join(dir, f.name), f.mode); err != nil {
				t.Fatal(err)
			}
		}
		if f.committed {
			committed = append(committed, f.name)
		} else {
			others = append(others, f.name)
		}
		if f.sent {
			want = append(want, f.name)
		}
	}
	committed = append(committed, ".vrooli/repo-contract.json")
	src := &gitWorkingTreeSource{
		repoDir: dir,
		copies:  checkoutCopies{dir: t.TempDir()},
		run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
			switch {
			case args[0] == "rev-parse" && slices.Contains(args, "--show-toplevel"):
				return []byte(dir + "\n"), nil
			case args[0] == "rev-parse":
				return []byte("deadbeef\n"), nil
			case args[0] == "ls-files" && slices.Contains(args, "-c"):
				return []byte(strings.Join(committed, "\x00") + "\x00"), nil
			case args[0] == "ls-files":
				return []byte(strings.Join(others, "\x00") + "\x00"), nil
			}
			return nil, nil
		},
	}
	snap, _, err := src.Snapshot(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(want)
	for _, name := range snap.Files {
		if !slices.Contains(want, name) {
			t.Errorf("%s would be sent", name)
		}
	}
	for _, name := range want {
		if !slices.Contains(snap.Files, name) {
			t.Errorf("%s would not be sent", name)
		}
	}
}
