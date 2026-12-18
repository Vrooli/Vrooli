package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPortalAccountAudienceMatchesPortalManifest(t *testing.T) {
	readManifest := func(path string, out any) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
	var issuer struct {
		Environment map[string]string `json:"environment"`
	}
	var portal struct {
		Authentication struct {
			Resource string `json:"resource"`
			Audience string `json:"audience"`
		} `json:"authentication"`
	}
	readManifest(filepath.Join("..", ".vrooli", "service.json"), &issuer)
	readManifest(filepath.Join("..", "..", "portal", ".vrooli", "service.json"), &portal)
	audiences := parseResourceAudiences(issuer.Environment["VROOLI_AUTH_RESOURCE_AUDIENCES"])
	if got := audiences[portal.Authentication.Resource]; got == "" || got != portal.Authentication.Audience {
		t.Fatalf("Portal account audience = %q, expected %q", got, portal.Authentication.Audience)
	}
}
