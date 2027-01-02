package main

import (
	"bytes"
	"context"
	"github.com/vrooli/cli-core/mcpcatalog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleDesktop = `{"installed":{"auth_uri":"https://accounts.google.com/o/oauth2/auth","token_uri":"https://oauth2.googleapis.com/token","client_id":"test.apps.googleusercontent.com","client_secret":"synthetic","unexpected":"ignored"}}`

func TestDesktopClientValidation(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(t.TempDir(), "client.json")
	for _, tc := range []struct {
		data string
		mode os.FileMode
		repo string
		ok   bool
	}{
		{sampleDesktop, 0600, root, true}, {sampleDesktop, 0644, root, false}, {sampleDesktop, 0600, filepath.Dir(p), false},
		{strings.Replace(sampleDesktop, "oauth2.googleapis.com", "example.org", 1), 0600, root, false},
		{strings.Replace(sampleDesktop, "accounts.google.com", "example.org", 1), 0600, root, false},
	} {
		if err := os.WriteFile(p, []byte(tc.data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, tc.mode); err != nil {
			t.Fatal(err)
		}
		data, err := desktopClient(p, tc.repo)
		if (err == nil) != tc.ok || bytes.Contains(data, []byte("unexpected")) {
			t.Fatal(err)
		}
	}
}
func TestDesktopAdapter(t *testing.T) {
	c, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	s, err := searchConsoleServer(c)
	if err != nil {
		t.Fatal(err)
	}
	for i := range c.Servers {
		if c.Servers[i].ID == "gsc" {
			c.Servers[i].Command = "other"
		}
	}
	if _, err = searchConsoleServer(c); err == nil {
		t.Fatal("accepted override")
	}
	dir := t.TempDir()
	client := filepath.Join(dir, "client.json")
	if err = os.WriteFile(client, []byte(sampleDesktop), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "uvx"), []byte(`#!/bin/sh
echo private-property
echo private-property >&2
[ "$GSC_ENABLE_WRITES" = 0 ] && [ -z "$CF_ACCESS_JWT_ASSERTION" ] && [ "$1" = "open-gsc-mcp==1.4.0" ] && [ "$2 $3 $4 $5" = "auth login --read-only --client-file" ] && [ -s "$6" ] && echo "$6" > "$HOME/staged"
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GSC_OAUTH_CLIENT_FILE", client)
	t.Setenv("CF_ACCESS_JWT_ASSERTION", "private")
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	var out bytes.Buffer
	if err = googleDesktopLogin(context.Background(), s, "", &out); err != nil {
		t.Fatal(err)
	}
	staged, err := os.ReadFile(filepath.Join(dir, "staged"))
	if err != nil || out.String() == "" || strings.Contains(out.String(), "private-property") {
		t.Fatal("login output")
	}
	if _, err = os.Stat(strings.TrimSpace(string(staged))); !os.IsNotExist(err) {
		t.Fatal("staging retained")
	}
}
