package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyPublisherPacketSampleBinding(t *testing.T) {
	for _, brokenField := range []string{"", "source_sha256", "sample_sha256", "invalid UTF-8"} {
		name := brokenField
		if name == "" {
			name = "matching"
		}
		t.Run(name, func(t *testing.T) {
			edition := strings.Repeat("a", 64)
			path := filepath.Join(t.TempDir(), "publisher.zip")
			writePublisherPacketFixture(t, path, edition, brokenField)
			app, err := NewApp()
			if err != nil {
				t.Fatal(err)
			}
			err = app.Run([]string{"--api-base", "http://127.0.0.1:1", "editions", "verify-packet", edition, path, "--json"})
			if brokenField == "" {
				if err != nil {
					t.Fatalf("matching receipt: %v", err)
				}
				return
			}
			if brokenField == "invalid UTF-8" {
				if err == nil || !strings.Contains(err.Error(), "reader-sample-receipt.json is not valid UTF-8 JSON") {
					t.Fatalf("invalid UTF-8 should fail metadata parsing, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "reader-sample-receipt.json does not bind") {
				t.Fatalf("mismatched %s should fail the receipt binding check, got %v", brokenField, err)
			}
		})
	}
}

func writePublisherPacketFixture(t *testing.T, path, edition, brokenField string) {
	t.Helper()
	const receiptName = "reader-sample-receipt.json"
	members := map[string][]byte{
		"print-interior.pdf": []byte("interior"),
		"publisher.epub":     []byte("EPUB"),
		"listing-draft.md":   []byte("listing"),
		"epubcheck.txt":      []byte("validation"),
		"reader-sample.pdf":  []byte("sample"),
	}
	digest := func(content []byte) string {
		return fmt.Sprintf("%x", sha256.Sum256(content))
	}
	receipt := map[string]string{
		"source_sha256": digest(members["print-interior.pdf"]),
		"sample_sha256": digest(members["reader-sample.pdf"]),
	}
	if brokenField != "" && brokenField != "invalid UTF-8" {
		receipt[brokenField] = strings.Repeat("0", 64)
	}
	encode := func(value any) []byte {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	members[receiptName] = encode(receipt)
	if brokenField == "invalid UTF-8" {
		data := members[receiptName]
		members[receiptName] = append(data[:len(data)-1], []byte(",\"note\":\"\xff\"}")...)
	}
	hashes := make(map[string]string, len(members))
	for name, content := range members {
		hashes[name] = digest(content)
	}
	members["manifest.json"] = encode(map[string]any{"edition_id": edition, "files_sha256": hashes})

	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for name, content := range members {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
}
