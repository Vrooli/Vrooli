package serviceorders

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type bundleTestFile struct {
	name, body string
}

func bundleTestInputs(t *testing.T, files []bundleTestFile) ([]byte, json.RawMessage) {
	t.Helper()
	var raw bytes.Buffer
	archive := zip.NewWriter(&raw)
	grant := make([]map[string]any, 0, len(files))
	for _, file := range files {
		member, err := archive.Create(file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write([]byte(file.body)); err != nil {
			t.Fatal(err)
		}
		grant = append(grant, map[string]any{
			"name": file.name, "bytes": len(file.body), "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(file.body))),
		})
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]any{"members": grant})
	if err != nil {
		t.Fatal(err)
	}
	return raw.Bytes(), input
}

func TestPDFBundleRequiresTheExactSafeMemberSet(t *testing.T) {
	pdf := bundleTestFile{"learner.pdf", "%PDF-1.7\nprintable"}
	guide := bundleTestFile{"guide.txt", "Print the learner copy."}
	bundle, input := bundleTestInputs(t, []bundleTestFile{pdf, guide})
	if !validPS2PDFBundle(bundle, input) {
		t.Fatal("verified PDF bundle was refused")
	}

	changed, _ := bundleTestInputs(t, []bundleTestFile{pdf, {"guide.txt", "Different instructions."}})
	if validPS2PDFBundle(changed, input) || validPS2PDFBundle(bundle, json.RawMessage(`{}`)) {
		t.Fatal("bundle must match the order's declared member digests")
	}

	for _, tc := range []struct {
		label string
		files []bundleTestFile
	}{
		{"no PDF", []bundleTestFile{guide}},
		{"wrong type", []bundleTestFile{{"learner.pdf", "No PDF header."}}},
		{"nested name", []bundleTestFile{pdf, {"sub/guide.txt", guide.body}}},
		{"case collision", []bundleTestFile{pdf, {"Learner.pdf", pdf.body}}},
		{"expanded size", []bundleTestFile{pdf, {"guide.txt", strings.Repeat("a", maxRehearsalFileBytes)}}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			body, manifest := bundleTestInputs(t, tc.files)
			if validPS2PDFBundle(body, manifest) {
				t.Fatal("unsafe or unsupported archive passed")
			}
		})
	}
}
