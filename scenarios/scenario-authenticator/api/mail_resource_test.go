package main

import (
	"encoding/json"
	"os"
	"testing"
)

func TestMailRecoveryAudience(t *testing.T) {
	data, err := os.ReadFile("../.vrooli/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct{ Environment map[string]string }
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	audiences := parseResourceAudiences(m.Environment["VROOLI_AUTH_RESOURCE_AUDIENCES"])
	if audiences["vrooli-mail"] != "scenario-authenticator:vrooli-mail" {
		t.Fatal("missing Mail owner recovery audience")
	}
}
