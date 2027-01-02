package support

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDecodeAcceptsEnvelopeAndRawJSON(t *testing.T) {
	tests := []struct {
		name string
		body string
		want bool
	}{
		{name: "envelope", body: `{"success":true,"data":{"ready":true}}`, want: true},
		{name: "raw", body: `{"ready":true}`, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var result struct {
				Ready bool `json:"ready"`
			}
			if err := Decode([]byte(test.body), &result); err != nil {
				t.Fatalf("Decode() error: %v", err)
			}
			if result.Ready != test.want {
				t.Fatalf("Decode() ready = %t, want %t", result.Ready, test.want)
			}
		})
	}
}

func TestDecodeReportsMalformedResponse(t *testing.T) {
	var result map[string]any
	err := Decode([]byte(`{"success":true,"data":{"ready":`), &result)
	if err == nil || !strings.Contains(err.Error(), "parse response") {
		t.Fatalf("Decode() error = %v, want response parse error", err)
	}
}

func TestReadJSONFileValidatesOptionalAndRequiredPaths(t *testing.T) {
	if raw, err := ReadJSONFile("", false); err != nil || raw != nil {
		t.Fatalf("ReadJSONFile(empty optional) = %s, %v; want nil, nil", raw, err)
	}
	if _, err := ReadJSONFile("", true); err == nil {
		t.Fatal("ReadJSONFile(empty required) error = nil")
	}

	path := filepath.Join(t.TempDir(), "payload.json")
	if err := os.WriteFile(path, []byte(`{"count":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := ReadJSONFile(path, true)
	if err != nil || string(raw) != `{"count":3}` {
		t.Fatalf("ReadJSONFile() = %s, %v", raw, err)
	}
}

func TestReadJSONFileRejectsMissingAndMalformedFiles(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.json")
	if _, err := ReadJSONFile(missing, true); err == nil {
		t.Fatal("ReadJSONFile(missing) error = nil")
	}
	malformed := filepath.Join(dir, "malformed.json")
	if err := os.WriteFile(malformed, []byte(`{"count":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadJSONFile(malformed, true); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("ReadJSONFile(malformed) error = %v", err)
	}
}

func TestWriteOutputCreatesParentAndPreservesBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "generated.json")
	want := []byte("{\"count\":2}\n")
	if err := WriteOutput(path, want); err != nil {
		t.Fatalf("WriteOutput() error: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestSplitCSVTrimsAndDropsEmptyFields(t *testing.T) {
	got := SplitCSV(" users, ,companies ,orders,, ")
	want := []string{"users", "companies", "orders"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitCSV() = %#v, want %#v", got, want)
	}
	if got := SplitCSV(" , "); len(got) != 0 {
		t.Fatalf("SplitCSV(blank) = %#v, want no fields", got)
	}
}

func TestParseFlagsAllowsFlagsAfterPositionals(t *testing.T) {
	flags := NewFlagSet("generate")
	count := flags.Int("count", 1, "record count")
	if err := ParseFlags(flags, []string{"input.json", "--count", "4"}); err != nil {
		t.Fatalf("ParseFlags() error: %v", err)
	}
	if *count != 4 {
		t.Fatalf("count = %d, want 4", *count)
	}
}
