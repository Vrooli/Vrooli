package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSpeechFixtureUsesDiagnosticThreshold(t *testing.T) {
	f, err := loadSpeechFixture("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text string
		pass bool
	}{
		{"The QUICK brown fox jumps.", true},
		{"The quick brown fox runs", true},
		{"The slow brown fox runs", false},
		{"The quick brown fox jumps with extra words", false},
		{"Thank you for watching.", false},
		{"...", false},
	} {
		if err := f.validate(tc.text); (err == nil) != tc.pass {
			t.Errorf("%q: %v", tc.text, err)
		}
	}
}

func TestCustomSpeechFixtureBindsInputsOnce(t *testing.T) {
	dir := t.TempDir()
	clip, ref := filepath.Join(dir, "clip.wav"), filepath.Join(dir, "reference")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(clip, "audio")
	if _, err := loadSpeechFixture(clip, "", true); err == nil {
		t.Fatal("record allowed without reference")
	}
	timing, err := loadSpeechFixture(clip, "", false)
	if err != nil || timing.provenance() != "unscored" {
		t.Fatalf("timing: %v", err)
	}
	write(ref, "...")
	if _, err := loadSpeechFixture(clip, ref, true); err == nil {
		t.Fatal("accepted no reference words")
	}
	write(ref, "Private words")
	f, err := loadSpeechFixture(clip, ref, true)
	if err != nil {
		t.Fatal(err)
	}
	write(clip, "other")
	write(ref, "different")
	if string(f.audio) != "audio" || f.validate("private words") != nil || strings.Contains(f.provenance(), "private") {
		t.Fatal("fixture changed or leaked")
	}
	other, err := loadSpeechFixture(clip, ref, true)
	if err != nil || f.provenance() == other.provenance() {
		t.Fatal("provenance did not change")
	}
}

func TestPeakRejectsOneIncorrectConcurrentResponse(t *testing.T) {
	f, err := loadSpeechFixture("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `{"text":"The quick brown fox jumps."}`)
			return
		}
		fmt.Fprint(w, `{"text":"This is unrelated speech."}`)
	}))
	defer srv.Close()
	if _, err := concurrentWhisper(srv.Client(), srv.URL, f, 2); err == nil || !strings.Contains(err.Error(), "speech smoke failed") {
		t.Fatalf("wrong peak result: %v", err)
	}
}
