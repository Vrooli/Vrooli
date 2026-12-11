package main

import (
	"bytes"
	"fmt"
	"testing"
)

func TestParseStagedCandidateIndexPreservesUnusualPaths(t *testing.T) {
	changed := map[string]struct{}{
		"space and (parens).txt": {},
		"line\nbreak\tname.txt":  {},
		"deleted.txt":            {},
	}
	index := []byte("100644 aaaaaaaa 0\tspace and (parens).txt\x00" +
		"100644 bbbbbbbb 0\tline\nbreak\tname.txt\x00")
	entries, err := parseStagedCandidateIndex(index, changed)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries["space and (parens).txt"].oid != "aaaaaaaa" || entries["line\nbreak\tname.txt"].oid != "bbbbbbbb" {
		t.Fatalf("entries = %#v", entries)
	}
	if _, ok := entries["deleted.txt"]; ok {
		t.Fatal("deleted path unexpectedly appeared in the index candidate")
	}
}

func TestParseStagedCandidateIndexRefusesIncompleteEntries(t *testing.T) {
	tests := []struct {
		name  string
		entry []byte
	}{
		{name: "unmerged", entry: []byte("100644 aaaaaaaa 2\tconflict.txt\x00")},
		{name: "submodule", entry: []byte("160000 aaaaaaaa 0\tmodule\x00")},
		{name: "non utf8 path", entry: append([]byte("100644 aaaaaaaa 0\t"), append([]byte{0xff}, 0)...)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseStagedCandidateIndex(test.entry, map[string]struct{}{"conflict.txt": {}, "module": {}, string([]byte{0xff}): {}}); err == nil {
				t.Fatal("expected incomplete candidate error")
			}
		})
	}
}

func TestParseStagedCandidateBlobsPreservesBinaryBytesAndBounds(t *testing.T) {
	const oid = "aaaaaaaa"
	content := []byte{'a', 0, 'b', 'c'}
	input := append([]byte(fmt.Sprintf("%s blob %d\n", oid, len(content))), content...)
	input = append(input, '\n')
	got, err := parseStagedCandidateBlobs(input, []string{oid})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[oid], content) {
		t.Fatalf("blob = %v, want %v", got[oid], content)
	}
	if _, err := parseStagedCandidateBlobs([]byte(fmt.Sprintf("%s blob %d\n", oid, maxCandidateSecurityBytes+1)), []string{oid}); err == nil {
		t.Fatal("expected oversized candidate rejection")
	}
}
