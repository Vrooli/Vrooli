package tts

import (
	"errors"
	"testing"
)

func TestVerifyCatalog_AllCovered(t *testing.T) {
	entries := []AdapterCatalogEntry{
		{TierProvider: "local:kokoro-local", Mapping: LocalKokoroMapping},
	}
	if err := VerifyCatalog(entries); err != nil {
		t.Fatalf("VerifyCatalog returned %v; want nil", err)
	}
}

func TestCanonicalVoiceIDsAreUnique(t *testing.T) {
	seen := make(map[string]struct{}, len(CanonicalVoiceIDs))
	for _, id := range CanonicalVoiceIDs {
		if id == "" {
			t.Fatal("CanonicalVoiceIDs contains an empty id")
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("CanonicalVoiceIDs contains duplicate %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestLocalKokoroMappingCoversEveryCanonicalVoice(t *testing.T) {
	if err := VerifyCatalog([]AdapterCatalogEntry{{TierProvider: "local:kokoro-local", Mapping: LocalKokoroMapping}}); err != nil {
		t.Fatalf("LocalKokoroMapping missing a canonical voice: %v", err)
	}
	for canonical, backend := range LocalKokoroMapping {
		if backend == "" {
			t.Fatalf("LocalKokoroMapping[%q] is empty", canonical)
		}
	}
}

func TestLocalVoiceMappingsMapEachCanonicalVoiceToADistinctBackendVoice(t *testing.T) {
	for name, mapping := range map[string]AdapterVoiceMap{
		"kokoro": LocalKokoroMapping,
		"kale":   LocalKaleMapping,
	} {
		seen := make(map[string]string, len(CanonicalVoiceIDs))
		for _, canonical := range CanonicalVoiceIDs {
			backend, ok := mapping[canonical]
			if !ok || backend == "" {
				t.Fatalf("%s mapping has no backend voice for %q", name, canonical)
			}
			if other, dup := seen[backend]; dup {
				t.Fatalf("%s maps both %q and %q to backend voice %q; requested canonical voices must be distinguishable", name, other, canonical, backend)
			}
			seen[backend] = canonical
		}
	}
}

func TestVerifyCatalog_MissingCanonical(t *testing.T) {
	partial := AdapterVoiceMap{
		"voice.feminine.warm":   "af_bella",
		"voice.neutral.default": "af_nicole",
	}
	err := VerifyCatalog([]AdapterCatalogEntry{
		{TierProvider: "test", Mapping: partial},
	})
	if err == nil {
		t.Fatal("VerifyCatalog returned nil; want missing-canonical error")
	}
	var missing *MissingCanonicalVoiceError
	if !errors.As(err, &missing) {
		t.Fatalf("err = %v; want *MissingCanonicalVoiceError", err)
	}
	if missing.Adapter != "test" {
		t.Errorf("Adapter = %q; want %q", missing.Adapter, "test")
	}
}

func TestVerifyCatalog_RejectsUnknownCanonical(t *testing.T) {
	mapping := AdapterVoiceMap{}
	for _, id := range CanonicalVoiceIDs {
		mapping[id] = "voice"
	}
	mapping["voice.unknown"] = "backend"
	if err := VerifyCatalog([]AdapterCatalogEntry{{TierProvider: "test", Mapping: mapping}}); err == nil {
		t.Fatal("VerifyCatalog accepted an undeclared canonical voice")
	}
}
