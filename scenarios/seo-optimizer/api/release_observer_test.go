package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestObserveReleaseRefusesUnboundOperations(t *testing.T) {
	for _, args := range [][]string{
		{"--page", "http://127.0.0.1"},
		{"--page", "https://site.example/", "--action", "https://elsewhere.example/#order"},
		{"--page", "https://site.example/", "--inventory", "anything.json"},
		{"--page", "https://site.example/", "--action", "/checkout"},
		{"--page", "https://site.example/?token=private"},
	} {
		dir := filepath.Join(t.TempDir(), "evidence")
		var log bytes.Buffer
		if observeRelease(append(args, "--scenario", "seo-optimizer", "--out", dir), &log, &log) != 2 {
			t.Fatal("unexpected admission", args)
		}
		if _, e := os.Stat(dir); !os.IsNotExist(e) {
			t.Fatal("wrote evidence before admission")
		}
	}
}
