package main

import (
	"encoding/json"
	"testing"
)

func TestResetArtifactCSVBlankPreservesEmptyJSONArray(t *testing.T) {
	scopes := splitCSV(" \t")
	if scopes == nil || len(scopes) != 0 {
		t.Fatalf("blank scopes = %#v, want non-nil empty slice", scopes)
	}

	body, err := json.Marshal(map[string][]string{"scope": scopes})
	if err != nil {
		t.Fatalf("marshal empty scopes: %v", err)
	}
	if string(body) != "{\"scope\":[]}" {
		t.Fatalf("empty scope JSON = %s, want {\"scope\":[]}", body)
	}
}
