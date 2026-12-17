package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnerLogin(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cloudflared"), []byte(`#!/bin/sh
[ "$*" = "access login --no-verbose --app https://console.example" ] || exit 5
echo synthetic.private.token
echo synthetic.private.token >&2
case "$MODE" in fail) exit 1;; noisy) echo "login details";; esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, mode := range []string{"", "fail", "noisy"} {
		t.Setenv("MODE", mode)
		token, err := ownerLogin(context.Background(), "https://console.example")
		if mode == "" {
			if err != nil || token != "synthetic.private.token" {
				t.Fatal("login failed", err)
			}
		} else if token != "" || err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("failed login must suppress output")
		}
	}
	for _, app := range []string{"http://console.example", "https://private@console.example", "https://console.example/?private", "https://console.example/#private", ""} {
		if _, err := ownerLogin(context.Background(), app); err == nil || !strings.Contains(err.Error(), "--access-app") {
			t.Fatal("unsafe app URL reached login")
		}
	}
}
