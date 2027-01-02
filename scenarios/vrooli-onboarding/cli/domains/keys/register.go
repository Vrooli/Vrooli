// Package keys shows the keys a person brings, and tries one at its provider. No
// command here takes or prints a value: storing one is "credentials provision".
package keys

import (
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	librarydomain "vrooli-onboarding/cli/domains/library"
)

const (
	listProcedure  = "/vrooli.vrooli_onboarding.v1.keys.KeysService/ListKeys"
	checkProcedure = "/vrooli.vrooli_onboarding.v1.keys.KeysService/CheckKey"

	name = "vrooli-onboarding keys"
	// onlyField is the field of a key that has just one.
	onlyField = "value"
)

// ManifestHandlers binds the keys commands of cli/manifest.json.
func ManifestHandlers(*cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"KeysService.ListKeys": cliapp.ProtoList(list, listReport),
		"KeysService.CheckKey": cliapp.ProtoMutation(check, checkReport),
	}
}

func list(ctx cliapp.OperationContext) (*keysv1.ListKeysResponse, error) {
	id, field := parse(ctx.Flag("key"))
	return librarydomain.Ask(ctx, listProcedure, &keysv1.ListKeysRequest{Target: librarydomain.Target(ctx), LogicalId: id, Field: field}, &keysv1.ListKeysResponse{})
}

// parse reads a key the way keys list prints it. A key with just one field needs no
// field.
func parse(key string) (id, field string) {
	id, field, _ = strings.Cut(key, ":")
	if id != "" && field == "" {
		field = onlyField
	}
	return id, field
}

func listReport(_ cliapp.OperationContext, answer *keysv1.ListKeysResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d keys on %s. Vrooli made %d more for itself", len(answer.GetKeys()), answer.GetComputer().GetName(), answer.GetOwnCount())},
		ResultsHeading: "Keys", ListShaped: true, ResultCount: len(answer.GetKeys()),
		RetrievalHints: []string{name + " check <key>", name + " list --json"},
	}
	if answer.GetTrouble() != "" {
		report.Summary = append(report.Summary, answer.GetTrouble())
	}
	for _, key := range answer.GetKeys() {
		report.Results = append(report.Results, line(key))
	}
	return report
}

// Page is where a person gives, changes or removes this key.
func Page(key *keysv1.Key) string {
	return "/keys/" + key.GetLogicalId() + "/" + key.GetField()
}

var states = map[keysv1.KeyState]string{
	keysv1.KeyState_KEY_STATE_STORED:  "here",
	keysv1.KeyState_KEY_STATE_MISSING: "missing",
	keysv1.KeyState_KEY_STATE_REFUSED: "refused by its provider",
}

func line(key *keysv1.Key) string {
	state := states[key.GetState()]
	if state == "" {
		state = "not known"
	}
	facts := []string{state}
	if key.GetCheckedAt() != nil {
		facts = append(facts, "tried "+key.GetCheckedAt().AsTime().Local().Format(time.DateTime))
	}
	var needs, uses []string
	for _, app := range key.GetWantedBy() {
		if app.GetRequired() {
			needs = append(needs, app.GetName())
		} else {
			uses = append(uses, app.GetName())
		}
	}
	if len(needs) > 0 {
		facts = append(facts, "needed by "+strings.Join(needs, ", "))
	}
	if len(uses) > 0 {
		facts = append(facts, "used by "+strings.Join(uses, ", "))
	}
	return fmt.Sprintf("%s (%s:%s): %s", key.GetName(), key.GetLogicalId(), key.GetField(), strings.Join(facts, ", "))
}

func check(ctx cliapp.OperationContext) (*keysv1.CheckKeyResponse, error) {
	id, field := parse(ctx.Positional("key"))
	return librarydomain.Ask(ctx, checkProcedure, &keysv1.CheckKeyRequest{Target: librarydomain.Target(ctx), LogicalId: id, Field: field}, &keysv1.CheckKeyResponse{})
}

func checkReport(_ cliapp.OperationContext, answer *keysv1.CheckKeyResponse) cliapp.MutationReport {
	key := answer.GetKey()
	if key.GetState() == keysv1.KeyState_KEY_STATE_REFUSED {
		report := cliapp.MutationReport{Result: []string{key.GetName() + " was refused by its provider."}}
		if key.GetObtainUrl() != "" {
			report.NextCommand = []string{"Make a new one at " + key.GetObtainUrl()}
		}
		return report
	}
	return cliapp.MutationReport{Result: []string{key.GetName() + " works."}}
}
