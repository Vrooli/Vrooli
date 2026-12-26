package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Account membership is durable. Only an explicit operator request may
// change it. Payment grants and wallet approvals are separate operations.
func ensureTempoScopes(call managerCall, grant bool) error {
	var owner string
	read := func(args ...string) ([]string, error) {
		raw, err := call(args...)
		var r struct {
			ID     string `json:"principal_id"`
			Camel  string `json:"principalId"`
			Scopes []string
		}
		if err != nil || json.Unmarshal(raw, &r) != nil {
			return nil, errors.New("cannot verify owner capabilities through scenario-authenticator")
		}
		if r.ID == "" {
			r.ID = r.Camel
		}
		if strings.TrimSpace(r.ID) == "" || (r.Camel != "" && r.Camel != r.ID) || (owner != "" && r.ID != owner) {
			return nil, errors.New("unconfirmed owner in scope response")
		}
		owner = r.ID
		return r.Scopes, nil
	}
	scopes, err := read("list-scopes")
	if err != nil {
		return err
	}
	required := []string{"treasury:read", "treasury:write"}
	for _, scope := range required {
		if slices.Contains(scopes, scope) {
			continue
		}
		if !grant {
			return fmt.Errorf("missing exact owner capability %s. To add missing treasury:read and treasury:write to your account and launch, run treasury rail tempo-launch --grant-owner-scopes", scope)
		}
		scopes, err = read("grant-scope", "--scope", scope)
		if err != nil || !slices.Contains(scopes, scope) {
			return fmt.Errorf("could not confirm %s. Check scenario-authenticator auth list-scopes --local-owner before retrying", scope)
		}
	}
	for _, scope := range required {
		if !slices.Contains(scopes, scope) {
			return errors.New("owner scopes changed during setup")
		}
	}
	return nil
}
