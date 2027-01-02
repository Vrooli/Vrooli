package accounts_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"compute-manager/internal/accounts"
)

// A key without a descriptor has no box to type it in.
func TestEveryKeyCanBeEntered(t *testing.T) {
	raw, err := os.ReadFile("../../../.vrooli/service.json")
	if err != nil {
		t.Fatal(err)
	}
	var service struct {
		Credentials struct {
			Descriptors []struct {
				LogicalID string `json:"logical_id"`
				Field     string `json:"field"`
				ObtainURL string `json:"obtain_url"`
			} `json:"descriptors"`
		} `json:"credentials"`
	}
	if err := json.Unmarshal(raw, &service); err != nil {
		t.Fatal(err)
	}
	var fields []string
	for _, d := range service.Credentials.Descriptors {
		if d.LogicalID == accounts.CredentialID {
			if d.ObtainURL == "" {
				t.Errorf("%s does not say where that key is made", d.Field)
			}
			fields = append(fields, d.Field)
		}
	}
	for _, p := range accounts.Catalogue() {
		for _, key := range []accounts.Key{p.Look, p.Rent, p.Watch} {
			if key.Field != "" && !slices.Contains(fields, key.Field) {
				t.Errorf("%s: nobody can enter %s", p.Name, key.Field)
			}
		}
	}
}
