package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"go.yaml.in/yaml/v3"
)

// AgentSessionGroup exposes persistent interactive agent sessions: retained
// goal/context, selected live observation modalities, batched coordinate-free
// actions, compact observations and human steering/takeover controls.
func AgentSessionGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	contextFlag := cliapp.Flag{Name: "context", Repeated: true, Description: "session context key=value (repeatable)"}
	modalityFlag := cliapp.Flag{Name: "modality", Repeated: true, Description: "live observation modality (repeatable; e.g. state, semantics)"}
	parseContext := func(ctx cliapp.RunContext) (map[string]any, error) {
		values := ctx.FlagValues("context")
		if len(values) == 0 {
			return nil, nil
		}
		out := map[string]any{}
		for _, raw := range values {
			key, value, found := strings.Cut(strings.TrimSpace(raw), "=")
			if !found || strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
				return nil, fmt.Errorf("context %q must be key=value", raw)
			}
			out[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
		return out, nil
	}
	resolveRevision := func(ctx cliapp.RunContext, id string) (int64, error) {
		if raw := strings.TrimSpace(ctx.Flag("expected-revision")); raw != "" {
			revision, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || revision <= 0 {
				return 0, fmt.Errorf("--expected-revision must be a positive integer")
			}
			return revision, nil
		}
		b, err := core.Request(http.MethodGet, "/agent-sessions/"+url.PathEscape(id), nil, nil)
		if err != nil {
			return 0, err
		}
		var response struct {
			Session struct {
				Revision int64 `json:"revision"`
			} `json:"session"`
		}
		if err := json.Unmarshal(b, &response); err != nil {
			return 0, fmt.Errorf("decode session revision: %w", err)
		}
		if response.Session.Revision <= 0 {
			return 0, fmt.Errorf("session snapshot did not include a revision")
		}
		return response.Session.Revision, nil
	}
	emitRequest := func(ctx cliapp.RunContext, method, path string, body any, title string) error {
		var raw []byte
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				return err
			}
			raw = encoded
		}
		b, err := core.Request(method, path, nil, raw)
		if err != nil {
			return err
		}
		return emit(ctx, b, title)
	}
	control := func(action, title string) cliapp.Command {
		return command(action, title, cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}}}, func(ctx cliapp.RunContext) error {
			return emitRequest(ctx, http.MethodPost, "/agent-sessions/"+url.PathEscape(ctx.Positional("id"))+"/"+action, map[string]any{}, title)
		})
	}
	return cliapp.SubcommandGroup{Name: "agent-session", Description: "Persistent interactive agent sessions: goal/context, switchable live observations, batched coordinate-free actions, delegated runs, steering and takeover", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("list", "List interactive agent sessions owned by the operator", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			return emitRequest(ctx, http.MethodGet, "/agent-sessions", nil, "Agent sessions")
		}),
		command("create", "Create a persistent interactive session on a device", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "device", Required: true, Description: "device id or unique name"}},
			Flags: []cliapp.Flag{
				{Name: "goal", Description: "session objective"},
				contextFlag,
				modalityFlag,
				{Name: "modalities", Description: "comma-separated live modalities (alternative to repeated --modality)"},
			},
		}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"device_id": ctx.Positional("device"), "goal": ctx.Flag("goal")}
			if contextValues, err := parseContext(ctx); err != nil {
				return err
			} else if len(contextValues) > 0 {
				body["context"] = contextValues
			}
			modalities := ctx.FlagValues("modality")
			if raw := strings.TrimSpace(ctx.Flag("modalities")); raw != "" {
				for _, part := range strings.Split(raw, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						modalities = append(modalities, trimmed)
					}
				}
			}
			if len(modalities) > 0 {
				body["modalities"] = modalities
			}
			return emitRequest(ctx, http.MethodPost, "/agent-sessions", body, "Agent session")
		}),
		command("get", "Read one interactive agent session with history and events", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}}}, func(ctx cliapp.RunContext) error {
			return emitRequest(ctx, http.MethodGet, "/agent-sessions/"+url.PathEscape(ctx.Positional("id")), nil, "Agent session")
		}),
		command("observe", "Read compact snapshots for selected modalities, optionally switching the selection", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}},
			Flags: []cliapp.Flag{modalityFlag, {Name: "modalities", Description: "comma-separated modalities"},
				{Name: "package", Description: "exact package for the logs modality"},
				{Name: "cdp", Description: "loopback CDP endpoint for console/network"},
				{Name: "inline-image", Bool: true, Description: "inline a bounded screenshot data URL"},
				{Name: "image-timeout-ms", Description: "screenshot capture timeout in milliseconds"}},
		}, func(ctx cliapp.RunContext) error {
			body := map[string]any{}
			modalities := ctx.FlagValues("modality")
			if raw := strings.TrimSpace(ctx.Flag("modalities")); raw != "" {
				for _, part := range strings.Split(raw, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						modalities = append(modalities, trimmed)
					}
				}
			}
			if len(modalities) > 0 {
				body["modalities"] = modalities
			}
			if value := strings.TrimSpace(ctx.Flag("package")); value != "" {
				body["package"] = value
			}
			if value := strings.TrimSpace(ctx.Flag("cdp")); value != "" {
				body["cdp_endpoint"] = value
			}
			if ctx.BoolFlag("inline-image") {
				body["inline_image"] = true
			}
			if raw := strings.TrimSpace(ctx.Flag("image-timeout-ms")); raw != "" {
				ms, err := strconv.Atoi(raw)
				if err != nil || ms <= 0 {
					return fmt.Errorf("--image-timeout-ms must be a positive integer")
				}
				body["image_timeout_ms"] = ms
			}
			return emitRequest(ctx, http.MethodPost, "/agent-sessions/"+url.PathEscape(ctx.Positional("id"))+"/observe", body, "Observation")
		}),
		command("act", "Execute a batch of coordinate-free actions under one session lease", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}},
			Flags: []cliapp.Flag{
				{Name: "action", Repeated: true, Description: "action JSON object (repeatable, ordered): {\"kind\":\"semantic-target\",\"target\":\"Settings\"}"},
				{Name: "actions", Description: "JSON array of actions (alternative to repeated --action)"},
				{Name: "expected-revision", Description: "session revision the batch was planned against (defaults to the current snapshot)"},
			},
		}, func(ctx cliapp.RunContext) error {
			actions := make([]any, 0)
			if raw := strings.TrimSpace(ctx.Flag("actions")); raw != "" {
				var parsed []any
				if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
					return fmt.Errorf("actions must be a JSON array: %w", err)
				}
				actions = append(actions, parsed...)
			}
			for _, raw := range ctx.FlagValues("action") {
				var action map[string]any
				if err := json.Unmarshal([]byte(raw), &action); err != nil {
					return fmt.Errorf("action %q must be a JSON object: %w", raw, err)
				}
				if len(action) == 0 {
					return fmt.Errorf("action %q is empty", raw)
				}
				actions = append(actions, action)
			}
			if len(actions) == 0 {
				return fmt.Errorf("provide at least one --action or --actions")
			}
			revision, err := resolveRevision(ctx, ctx.Positional("id"))
			if err != nil {
				return err
			}
			return emitRequest(ctx, http.MethodPost, "/agent-sessions/"+url.PathEscape(ctx.Positional("id"))+"/act", map[string]any{"actions": actions, "expected_revision": revision}, "Action batch")
		}),
		command("run", "Delegate the session goal to a bounded background agent run that consumes steering between iterations", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}},
			Flags: append([]cliapp.Flag{
				{Name: "expected-revision", Description: "session revision the run was planned against (defaults to the current snapshot)"},
				{Name: "skill-available", Bool: true, Description: "confirm the device-control skill is available"},
				{Name: "dry-run", Bool: true, Description: "plan without actuating"},
				{Name: "confirmed", Bool: true, Description: "confirm risk-gated actions for this run"},
				{Name: "planning-mode", Values: []string{"automatic", "direct", "decide_accurate_controller"}, Description: "validated planning route (default automatic; omitted so a route-selected runtime can apply)"},
				{Name: "observation-preference", Description: "semantic-first, image-first, semantic-only, or image-only"},
				{Name: "max-iterations", Description: "run iteration ceiling (1-8)"},
				{Name: "max-duration-ms", Description: "run time ceiling in milliseconds"},
				{Name: "planner-timeout-ms", Description: "per planner call timeout override in milliseconds (100-120000)"},
				{Name: "planner-max-output-tokens", Description: "per planner call output token ceiling (8-4096)"},
				{Name: "navigation-memory", Values: []string{"auto", "disabled"}, Description: "confirmed navigation-memory replay policy (omit to use a route-selected runtime)"},
				{Name: "graph", Description: "path to a JSON or YAML live agent graph document (requires planning_mode automatic)"},
				{Name: "expect-selected", Description: "independently verify this exact control is selected"},
				{Name: "expect-foreground-package", Description: "independently verify this exact package is foreground"},
				{Name: "expect-screen-state", Description: "independently verify screen power state (on or off)"},
			}, routeCaptureFlags...),
		}, func(ctx cliapp.RunContext) error {
			revision, err := resolveRevision(ctx, ctx.Positional("id"))
			if err != nil {
				return err
			}
			body := map[string]any{
				"expected_revision": revision,
				"skill_available":   ctx.BoolFlag("skill-available"),
				"dry_run":           ctx.BoolFlag("dry-run"),
				"confirmed":         ctx.BoolFlag("confirmed"),
			}
			if value := strings.TrimSpace(ctx.Flag("planning-mode")); value != "" {
				body["planning_mode"] = value
			}
			if value := strings.TrimSpace(ctx.Flag("observation-preference")); value != "" {
				body["observation_preference"] = value
			}
			if value := strings.TrimSpace(ctx.Flag("navigation-memory")); value != "" {
				body["navigation_memory"] = value
			}
			if path := strings.TrimSpace(ctx.Flag("graph")); path != "" {
				raw, readErr := os.ReadFile(path)
				if readErr != nil {
					return fmt.Errorf("read live graph: %w", readErr)
				}
				var graph map[string]any
				if parseErr := yaml.Unmarshal(raw, &graph); parseErr != nil {
					return fmt.Errorf("parse live graph: %w", parseErr)
				}
				if len(graph) == 0 {
					return fmt.Errorf("live graph document %q is empty", path)
				}
				body["graph"] = graph
			}
			for flag, key := range map[string]string{
				"max-iterations": "max_iterations", "max-duration-ms": "max_duration_ms",
				"planner-timeout-ms": "planner_timeout_ms", "planner-max-output-tokens": "planner_max_output_tokens",
			} {
				if raw := strings.TrimSpace(ctx.Flag(flag)); raw != "" {
					value, convErr := strconv.Atoi(raw)
					if convErr != nil || value <= 0 {
						return fmt.Errorf("--%s must be a positive integer", flag)
					}
					body[key] = value
				}
			}
			for flag, key := range map[string]string{"expect-selected": "expect_selected", "expect-foreground-package": "expect_foreground_package", "expect-screen-state": "expect_screen_state"} {
				if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
					body[key] = value
				}
			}
			route, routeErr := parseRouteCapture(ctx)
			if routeErr != nil {
				return routeErr
			}
			if route != nil {
				body["route"] = route
			}
			return emitRequest(ctx, http.MethodPost, "/agent-sessions/"+url.PathEscape(ctx.Positional("id"))+"/run", body, "Agent run delegated")
		}),
		control("pause", "Pause a session at the next action boundary"),
		control("resume", "Resume a paused session"),
		control("cancel", "Cancel a session and interrupt an action in flight"),
		control("take-over", "Yield device control to a person and interrupt an action in flight"),
		control("release", "Return control from a person to the session"),
		command("steer", "Record a correction or replace the session objective", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}},
			Flags: []cliapp.Flag{
				{Name: "instruction", Required: true, Description: "correction, context or new objective"},
				{Name: "replace-goal", Bool: true, Description: "replace the current goal instead of appending steering context"},
			},
		}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"instruction": ctx.Flag("instruction"), "replace_goal": ctx.BoolFlag("replace-goal")}
			return emitRequest(ctx, http.MethodPost, "/agent-sessions/"+url.PathEscape(ctx.Positional("id"))+"/steer", body, "Steering")
		}),
		command("configure", "Update a live session goal, context or observation selection", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}},
			Flags: []cliapp.Flag{
				{Name: "goal", Description: "replacement objective"},
				contextFlag,
				modalityFlag,
				{Name: "modalities", Description: "comma-separated live modalities"},
			},
		}, func(ctx cliapp.RunContext) error {
			body := map[string]any{}
			if ctx.Flag("goal") != "" {
				body["goal"] = ctx.Flag("goal")
			}
			if contextValues, err := parseContext(ctx); err != nil {
				return err
			} else if len(contextValues) > 0 {
				body["context"] = contextValues
			}
			modalities := ctx.FlagValues("modality")
			if raw := strings.TrimSpace(ctx.Flag("modalities")); raw != "" {
				for _, part := range strings.Split(raw, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						modalities = append(modalities, trimmed)
					}
				}
			}
			if len(modalities) > 0 {
				body["modalities"] = modalities
			}
			if len(body) == 0 {
				return fmt.Errorf("provide --goal, --context or a modality to configure")
			}
			return emitRequest(ctx, http.MethodPost, "/agent-sessions/"+url.PathEscape(ctx.Positional("id"))+"/configure", body, "Session configured")
		}),
		command("events", "Follow one interactive agent session's events", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "agent session id"}},
			Flags:       []cliapp.Flag{{Name: "after", Description: "replay events after this sequence number"}},
		}, func(ctx cliapp.RunContext) error {
			path := "/agent-sessions/" + url.PathEscape(ctx.Positional("id")) + "/events"
			if after := strings.TrimSpace(ctx.Flag("after")); after != "" {
				path += "?after=" + url.QueryEscape(after)
			}
			return streamDeviceEvents(ctx, core, path)
		}),
	}}
}
