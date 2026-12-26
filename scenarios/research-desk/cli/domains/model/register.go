// Package model exposes `research-desk model <verb>`, which runs the research
// model evaluator, skills/research-coordination/scripts/model.py, with the
// same verb and flags. The evaluator runs from topic files. The CLI adds
// the live courier projection to explain and plan when Research Desk is available.
package model

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	operatorv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/operator"
	operatorconnect "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/operator/operator_v1connect"
)

// GroupName is the manifest group this package owns.
const GroupName = "model"

// Script is model.py's place in the scenario, relative to the scenario root.
const Script = "skills/research-coordination/scripts/model.py"

const supervisionScript = "skills/research-coordination/scripts/supervision.py"

// Register builds the model command. cliRoot is the CLI source folder the
// installer baked in; the script sits beside it in the scenario.
func Register(core *cliapp.ScenarioApp, manifest []byte, cliRoot string) (cliapp.CommandGroup, error) {
	handler := cliapp.Passthrough(func(ctx cliapp.OperationContext) (cliapp.PassthroughSpec, error) {
		return Spec(ctx, cliRoot, false)
	})
	// --json is parsed by cli-core itself, so the run reads it from the full
	// context and forwards it to the script.
	handler.Run = func(ctx cliapp.RunContext) error {
		spec, err := Spec(ctx, cliRoot, ctx.JSON())
		if err != nil {
			return err
		}
		verb := ctx.Positional("verb")
		if core != nil && (verb == "explain" || verb == "plan") && !ctx.FlagProvided("home") {
			topics := ctx.Flag("topics")
			if verb == "explain" {
				topics = ctx.Flag("topic")
			}
			httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
			client := operatorconnect.NewOperatorServiceClient(httpClient, baseURL)
			spec.Env = append(spec.Env, "RESEARCH_DESK_WORKER_COURIER="+courierSnapshot(client, topics))
		}
		return cliapp.RunPassthrough(spec, ctx.Stdout(), ctx.Stderr())
	}
	supervision := cliapp.Passthrough(func(ctx cliapp.OperationContext) (cliapp.PassthroughSpec, error) {
		return scriptSpec(ctx, cliRoot, supervisionScript, "query", false)
	})
	supervision.Run = func(ctx cliapp.RunContext) error {
		spec, err := scriptSpec(ctx, cliRoot, supervisionScript, "query", false)
		if err != nil {
			return err
		}
		if !ctx.JSON() {
			spec.Args = append(spec.Args, "--human")
		}
		return cliapp.RunPassthrough(spec, ctx.Stdout(), ctx.Stderr())
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, map[string]cliapp.PrimitiveHandler{
		"model": handler, "supervision": supervision,
	})
	if err != nil {
		return cliapp.CommandGroup{}, fmt.Errorf("model: load from manifest: %w", err)
	}
	return cliapp.CommandGroup{Title: "Research model", Commands: group.Subcommands}, nil
}

// Spec is the python3 invocation for one parsed command: the verb, then every
// flag the caller supplied, in manifest order.
func Spec(ctx cliapp.OperationContext, cliRoot string, json bool) (cliapp.PassthroughSpec, error) {
	return scriptSpec(ctx, cliRoot, Script, ctx.Positional("verb"), json)
}

func scriptSpec(ctx cliapp.OperationContext, cliRoot, relativeScript, verb string, json bool) (cliapp.PassthroughSpec, error) {
	script := filepath.Join(cliRoot, "..", relativeScript)
	name := filepath.Base(relativeScript)
	if cliRoot == "" {
		return cliapp.PassthroughSpec{}, fmt.Errorf("%s cannot be located: this CLI was built without its source folder; run python3 -I <scenario>/%s directly", name, relativeScript)
	}
	if _, err := os.Stat(script); err != nil {
		return cliapp.PassthroughSpec{}, fmt.Errorf("%s cannot be located at %s (%v); run python3 -I <scenario>/%s directly", name, script, err, relativeScript)
	}
	args := []string{"-I", script, verb}
	for _, flag := range ctx.Schema().Flags {
		if !ctx.FlagProvided(flag.Name) {
			continue
		}
		if flag.Bool {
			args = append(args, "--"+flag.Name)
			continue
		}
		for _, value := range ctx.FlagValues(flag.Name) {
			args = append(args, "--"+flag.Name, value)
		}
	}
	if json {
		args = append(args, "--json")
	}
	return cliapp.PassthroughSpec{Command: "python3", Args: args}, nil
}

// Project the live no-send courier plan. The evaluator joins these rows to its
// exact file source and can still explain the work with the service offline.
func courierSnapshot(client operatorconnect.OperatorServiceClient, topics string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	response, err := client.ListNeedsYou(ctx, connect.NewRequest(&operatorv1.ListNeedsYouRequest{}))
	if err != nil {
		return "unavailable"
	}
	type delivery struct {
		ID       string   `json:"id"`
		Sources  []string `json:"sources"`
		Reason   string   `json:"reason"`
		Why      string   `json:"why"`
		AskID    string   `json:"ask_id,omitempty"`
		AskState string   `json:"ask_state,omitempty"`
	}
	items := make([]delivery, 0)
	requested := make(map[string]bool)
	for _, topic := range strings.Split(topics, ",") {
		requested[topic] = true
	}
	for _, item := range response.Msg.GetItems() {
		step := item.GetCourier()
		route, key, _ := strings.Cut(step.GetKey(), "/")
		scope, _, hasItem := strings.Cut(key, "/")
		topic, topicDecision := strings.CutPrefix(scope, "topic:")
		if (route != "research-desk" && route != "research-desk-notice") || !topicDecision || !hasItem || !requested[topic] {
			continue
		}
		items = append(items, delivery{ID: item.GetId(), Sources: item.GetSources(),
			Reason: step.GetReason().String(), Why: step.GetWhy(), AskID: step.GetAskId(), AskState: step.GetAskState()})
	}
	snapshot := struct {
		Items     []delivery `json:"items"`
		HubReason string     `json:"hub_reason,omitempty"`
	}{Items: items}
	if status := response.Msg.GetCourier(); !status.GetHubRead() {
		snapshot.HubReason = status.GetHubReason()
	}
	payload, _ := json.Marshal(snapshot)
	return string(payload)
}
