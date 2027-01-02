package models

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const servingRollbackReason = "Prose Studio promotion failed verification; restoring the prior private catalog pointer."

func stringsValidUTF8ControlFree(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func noPreviousVariant(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "no previous variant") ||
		strings.Contains(message, "no earlier variant") ||
		strings.Contains(message, "has no current variant")
}

// rollbackVariant restores the prior private catalog pointer after a failed
// promotion commit. A first-ever role has no previous variant in Forge; the
// operation fails closed and never reports an empty or failed rollback as safe.
func (s trainingStore) rollbackVariant(ctx context.Context, job jobRecord, route localModel) error {
	raw, e := s.forge(ctx, "variants", "rollback", "--role", route.ResourceRole, "--reason", servingRollbackReason, "--json")
	if e != nil {
		if noPreviousVariant(e) {
			return errors.New("Forge refused catalog rollback because this first-ever private role has no previous variant. No usable voice receipt was stored; quarantine the private role and remove the failed catalog entry manually.")
		}
		return errors.New("Forge did not restore the previous private catalog pointer. No usable voice receipt was stored; check the private role and quarantine it if no prior variant exists.")
	}
	var reply struct {
		Current struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"current"`
	}
	if json.Unmarshal(raw, &reply) != nil {
		return errors.New("Forge returned an unreadable catalog rollback receipt. No usable voice receipt was stored; check the private role.")
	}
	if reply.Current.Role != route.ResourceRole || reply.Current.ID == "" || reply.Current.ID == job.ID {
		return errors.New("Forge did not confirm a different prior variant for this private role. No usable voice receipt was stored; check or quarantine the private role.")
	}
	return nil
}
