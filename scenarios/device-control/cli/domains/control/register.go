package control

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	connectrpc "connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	agentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents"
	agentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents/agents_v1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/flowbundle"
)

func Group(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return groupWithClock(core, time.Now)
}

func groupWithClock(core *cliapp.ScenarioApp, now func() time.Time) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "device", Description: "Inventory and onboard governed devices", NeedsAPI: true, Subcommands: append(append(inspectionCommands(core), userVerbsWithClock(core, now)...), []cliapp.Command{
		deviceFramesCommand(core),
		deviceMediaOpenCommand(core),
		deviceMediaPullCommand(core),
		deviceMediaCloseCommand(core),
		deviceMediaStreamCommand(core),
		deviceGuestOpenCommand(core),
		deviceGuestCloseCommand(core),
		deviceGuestStatusCommand(core),
		command("list", "List known devices without scanning. Use device discover --scope android to refresh Android targets", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "all", Bool: true, Description: "include unreachable and retained-but-absent rows"}, {Name: "full", Bool: true, Description: "print the complete inventory with every capability probe"}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/devices", nil, nil)
			if err != nil {
				return err
			}
			if ctx.BoolFlag("full") {
				return emit(ctx, b, "Devices")
			}
			compact, err := compactDevicesAt(b, ctx.BoolFlag("all"), now().UTC())
			if err != nil {
				return err
			}
			return emitValue(ctx, compact, "Devices")
		}),
		command("relations", "List unconfirmed transport correlation candidates", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/devices/relations", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Transport relation candidates")
		}),
		command("diagnostics", "List retained stale device observations", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/devices/diagnostics", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device diagnostics")
		}),
		command("describe", "Describe one device and every transport capability profile", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/devices/"+ctx.Positional("id"), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device description")
		}),
		command("state", "Read live state from a device", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/devices/"+ctx.Positional("id")+"/state", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device state")
		}),
		command("observations", "Show what you can observe on a device, per transport, and how to acquire it", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/observations", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device observation surface")
		}),
		command("surface", "Show everything a device can do and observe in one read, with every gap and its fix", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{{Name: "state", Bool: true, Description: "also read the live state (probes the device)"}}}, func(ctx cliapp.RunContext) error {
			path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/surface"
			if ctx.BoolFlag("state") {
				path += "?state=1"
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device surface")
		}),
		command("routes", "Show server-owned route plans for a device's operations, with reasons for each candidate transport", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "operation", Description: "resolve one operation: frame, record, key, text, tap, swipe, navigate, media, property, volume, screen, app-lifecycle, semantics, logs, controller or pairing"},
			{Name: "transport", Description: "pin one transport name or strategy id; an unavailable pin is never substituted"},
			{Name: "key", Description: "exact key name for operation=key"},
			{Name: "property", Description: "property name for operation=property or volume"},
			{Name: "state-domain", Description: "required property state domain, for example physical_output or receiver_volume"},
			{Name: "media-action", Description: "declared media or volume action for operation=media or volume"},
			{Name: "writable", Bool: true, Description: "require a writable property for operation=property"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			for flag, field := range map[string]string{"operation": "operation", "transport": "transport", "key": "key", "property": "property", "state-domain": "state_domain", "media-action": "media_action"} {
				if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
					query.Set(field, value)
				}
			}
			if ctx.BoolFlag("writable") {
				query.Set("writable", "1")
			}
			path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/routes"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device route plans")
		}),
		command("applications", "List installed applications with their declared storage locations and the current foreground app", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/applications", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device applications")
		}),
		command("app-data", "List bounded metadata below an installed application's declared data directory through the platform authority", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "package", Required: true, Description: "exact application package identity"},
			{Name: "path", Description: "clean path relative to the application's declared data directory"},
			{Name: "limit", Description: "maximum entries to return (default 50, maximum 200)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if value := strings.TrimSpace(ctx.Flag("path")); value != "" {
				query.Set("path", value)
			}
			if value := strings.TrimSpace(ctx.Flag("limit")); value != "" {
				query.Set("limit", value)
			}
			path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/applications/" + url.PathEscape(ctx.Flag("package")) + "/data"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Application data")
		}),
		command("app-data-file", "Read bounded bytes of one regular file below an installed application's declared data directory", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "package", Required: true, Description: "exact application package identity"},
			{Name: "path", Required: true, Description: "clean file path relative to the application's declared data directory"},
			{Name: "max-bytes", Description: "maximum bytes to read (default 65536, maximum 262144)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			query.Set("path", ctx.Flag("path"))
			if value := strings.TrimSpace(ctx.Flag("max-bytes")); value != "" {
				query.Set("max_bytes", value)
			}
			path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/applications/" + url.PathEscape(ctx.Flag("package")) + "/data/file?" + query.Encode()
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Application data file")
		}),
		command("app-data-export", "Read one resumable bounded chunk of a regular file below an installed application's declared data directory", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "package", Required: true, Description: "exact application package identity"},
			{Name: "path", Required: true, Description: "clean file path relative to the application's declared data directory"},
			{Name: "offset", Description: "byte offset to start the chunk at (default 0; supports offsets above 32 MiB)"},
			{Name: "max-bytes", Description: "maximum chunk bytes (default 1048576, maximum 4194304)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			query.Set("path", ctx.Flag("path"))
			if value := strings.TrimSpace(ctx.Flag("offset")); value != "" {
				if _, err := strconv.ParseUint(value, 10, 64); err != nil {
					return fmt.Errorf("--offset must be a non-negative integer")
				}
				query.Set("offset", value)
			}
			if value := strings.TrimSpace(ctx.Flag("max-bytes")); value != "" {
				parsed, err := strconv.Atoi(value)
				if err != nil || parsed < 0 {
					return fmt.Errorf("--max-bytes must be a non-negative integer")
				}
				query.Set("max_bytes", value)
			}
			path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/applications/" + url.PathEscape(ctx.Flag("package")) + "/data/export?" + query.Encode()
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Application data export")
		}),
		command("app-data-query", "Run one bounded read-only SQL query against a SQLite database below an installed application's declared data directory", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "package", Required: true, Description: "exact application package identity"},
			{Name: "path", Required: true, Description: "clean SQLite file path relative to the application's declared data directory"},
			{Name: "query", Required: true, Description: "one read-only SELECT or WITH SQL statement"},
			{Name: "max-rows", Description: "maximum rows to return (default 50, maximum 200)"},
			{Name: "max-bytes", Description: "maximum result bytes (default 65536, maximum 262144)"},
			{Name: "max-snapshot-bytes", Description: "legacy snapshot limit validated for compatibility (maximum 536870912); Android queries run on-device without a host snapshot"},
		}}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"path": ctx.Flag("path"), "query": ctx.Flag("query")}
			for flag, field := range map[string]string{"max-rows": "max_rows", "max-bytes": "max_bytes"} {
				if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
					parsed, err := strconv.Atoi(value)
					if err != nil || parsed < 0 {
						return fmt.Errorf("--%s must be a non-negative integer", flag)
					}
					body[field] = parsed
				}
			}
			if value := strings.TrimSpace(ctx.Flag("max-snapshot-bytes")); value != "" {
				parsed, err := strconv.ParseInt(value, 10, 64)
				if err != nil || parsed < 0 {
					return fmt.Errorf("--max-snapshot-bytes must be a non-negative integer")
				}
				body["max_snapshot_bytes"] = parsed
			}
			encoded, err := json.Marshal(body)
			if err != nil {
				return err
			}
			path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/applications/" + url.PathEscape(ctx.Flag("package")) + "/data/query"
			b, err := core.Request(http.MethodPost, path, nil, encoded)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Application data query")
		}),
		command("app-data-write", "Apply one confirmed, lease-owned SQLite write or bounded atomic migration to an installed application's declared data directory", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "package", Required: true, Description: "exact application package identity"},
			{Name: "path", Required: true, Description: "clean SQLite file path relative to the application's declared data directory"},
			{Name: "statement", Required: true, Repeated: true, Description: "one INSERT, UPDATE, DELETE or REPLACE SQL statement; repeat for a bounded atomic DDL/DML migration"},
			{Name: "lease", Required: true, Description: "held control lease token"},
			{Name: "actor", Default: "cli", Description: "audit actor"},
			{Name: "confirmed", Bool: true, Description: "explicitly confirm this database write"},
			{Name: "expect-changes", Description: "optional affected-row count assertion; a mismatch rolls back"},
			{Name: "max-snapshot-bytes", Description: "explicit SQLite snapshot/backup limit in bytes (default 33554432, maximum 536870912)"},
			{Name: "stream", Bool: true, Description: "stream stage and per-chunk progress events and the final result over SSE"},
		}}, func(ctx cliapp.RunContext) error {
			statements := ctx.FlagValues("statement")
			if len(statements) == 0 {
				return fmt.Errorf("--statement is required")
			}
			body := map[string]any{
				"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"), "confirmed": ctx.BoolFlag("confirmed"),
				"path": ctx.Flag("path"),
			}
			if len(statements) == 1 {
				body["statement"] = statements[0]
			} else {
				body["statements"] = statements
			}
			if value := strings.TrimSpace(ctx.Flag("expect-changes")); value != "" {
				if len(statements) > 1 {
					return fmt.Errorf("--expect-changes applies only to a single --statement")
				}
				parsed, err := strconv.ParseInt(value, 10, 64)
				if err != nil || parsed < 0 {
					return fmt.Errorf("--expect-changes must be a non-negative integer")
				}
				body["expected_changes"] = parsed
			}
			if value := strings.TrimSpace(ctx.Flag("max-snapshot-bytes")); value != "" {
				parsed, err := strconv.ParseInt(value, 10, 64)
				if err != nil || parsed < 0 {
					return fmt.Errorf("--max-snapshot-bytes must be a non-negative integer")
				}
				body["max_snapshot_bytes"] = parsed
			}
			encoded, err := json.Marshal(body)
			if err != nil {
				return err
			}
			path := "/devices/" + url.PathEscape(ctx.Positional("id")) + "/applications/" + url.PathEscape(ctx.Flag("package")) + "/data/write"
			if ctx.BoolFlag("stream") {
				return streamDeviceWrite(ctx, core, path+"/stream", encoded)
			}
			b, err := core.Request(http.MethodPost, path, nil, encoded)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Application data write")
		}),
		command("plan", "Resolve a goal to a deterministic route (or the observation it needs) before spending inference", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "goal", Required: true, Description: "the goal to route, for example: open package:com.example.app"},
			{Name: "expect-foreground", Description: "expected foreground package for a typed launch route"},
			{Name: "probe", Bool: true, Description: "allow one bounded semantic read to attempt the semantic-label route"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			query.Set("goal", ctx.Flag("goal"))
			if expected := ctx.Flag("expect-foreground"); expected != "" {
				query.Set("expect_foreground", expected)
			}
			if ctx.BoolFlag("probe") {
				query.Set("probe", "1")
			}
			b, err := core.Request(http.MethodGet, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/plan?"+query.Encode(), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device plan")
		}),
		command("run", "Execute a goal by its cheapest deterministic route in one call, or report the observation it needs; never spends inference", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "goal", Required: true, Description: "the goal to perform, for example: open package:com.example.app"},
			{Name: "expect-foreground", Description: "expected foreground package for a typed launch route"},
			{Name: "probe", Bool: true, Description: "allow one bounded semantic read to attempt the semantic-label route"},
			{Name: "dry-run", Bool: true, Description: "resolve and validate the route but suppress the actuation"},
			{Name: "actor", Default: "cli", Description: "audit actor"},
		}}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"goal": ctx.Flag("goal"), "actor": ctx.Flag("actor")}
			if expected := ctx.Flag("expect-foreground"); expected != "" {
				body["expect_foreground"] = expected
			}
			if ctx.BoolFlag("probe") {
				body["probe"] = true
			}
			if ctx.BoolFlag("dry-run") {
				body["dry_run"] = true
			}
			raw, err := core.Request(http.MethodPost, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/run", nil, mustJSON(body))
			if err != nil {
				return err
			}
			return reportGoalRun(ctx, raw)
		}),
		command("performance", "Measure one device's performance and triage it (read-only)", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "sample-seconds", Default: "2", Description: "CPU sampling window, 1 to 5 seconds"},
			{Name: "top", Default: "25", Description: "resource consumers to retain, 1 to 200"},
			{Name: "package", Description: "also observe frame performance for this exact package"},
			{Name: "transport", Description: "exact observed transport profile"},
			{Name: "baseline", Description: "path to a previously saved snapshot JSON to compare against"},
			{Name: "out", Description: "write the observed snapshot JSON to this path for a later comparison"},
		}}, func(ctx cliapp.RunContext) error {
			sample, err := strconv.Atoi(ctx.Flag("sample-seconds"))
			if err != nil || sample < 1 || sample > 5 {
				return fmt.Errorf("sample-seconds must be between 1 and 5")
			}
			top, err := strconv.Atoi(ctx.Flag("top"))
			if err != nil || top < 1 || top > 200 {
				return fmt.Errorf("top must be between 1 and 200")
			}
			body := map[string]any{"sample_ms": sample * 1000, "top": top, "package": ctx.Flag("package"), "transport": ctx.Flag("transport")}
			if path := ctx.Flag("baseline"); path != "" {
				raw, err := os.ReadFile(path)
				if err != nil {
					return fmt.Errorf("read baseline snapshot: %w", err)
				}
				var snapshot any
				if err := json.Unmarshal(raw, &snapshot); err != nil {
					return fmt.Errorf("parse baseline snapshot: %w", err)
				}
				body["baseline"] = snapshot
			}
			payload, _ := json.Marshal(body)
			b, err := core.Request(http.MethodPost, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/performance", nil, payload)
			if err != nil {
				return err
			}
			if path := ctx.Flag("out"); path != "" {
				var envelope struct {
					Snapshot json.RawMessage `json:"snapshot"`
				}
				if err := json.Unmarshal(b, &envelope); err == nil && len(envelope.Snapshot) > 0 {
					pretty, _ := json.MarshalIndent(envelope.Snapshot, "", "  ")
					if err := os.WriteFile(path, pretty, 0o644); err != nil {
						return fmt.Errorf("write snapshot: %w", err)
					}
				}
			}
			return emit(ctx, b, "Device performance")
		}),
		command("semantics", "Read a bounded accessibility snapshot from a device", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{{Name: "lease", Description: "existing device lease; acquired automatically if omitted"}, {Name: "transport", Description: "exact observed transport profile"}, {Name: "actor", Default: "cli", Description: "lease actor"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/semantics", map[string]any{"lease_token": ctx.Flag("lease"), "transport": ctx.Flag("transport"), "actor": ctx.Flag("actor")}, "Device semantics")
		}),
		command("capture", "Low-level evidence capture by explicit kind (screenshot, recording, logs); prefer the screenshot and record verbs", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "exact device id or unique name"}}, Flags: []cliapp.Flag{{Name: "kind", Required: true, Description: "screenshot, recording, logs, console, or network"}, {Name: "seconds", Default: "5", Description: "recording duration, 1 to 30 seconds"}, {Name: "require-audio", Bool: true, Description: "opt in to playback audio; Android requires on-device consent for each session and verifies the audio track"}, {Name: "package", Description: "exact application package for logs"}, {Name: "wake", Bool: true, Description: "wake the screen first (screenshot and recording)"}, {Name: "home", Bool: true, Description: "wake and press Home first"}, {Name: "actor", Default: "cli", Description: "audit actor"}}}, func(ctx cliapp.RunContext) error {
			seconds, err := strconv.Atoi(ctx.Flag("seconds"))
			if err != nil || seconds < 1 || seconds > 30 {
				return fmt.Errorf("seconds must be between 1 and 30")
			}
			return post(ctx, core, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/capture", map[string]any{"kind": ctx.Flag("kind"), "seconds": seconds, "package": ctx.Flag("package"), "require_audio": ctx.BoolFlag("require-audio"), "wake": ctx.BoolFlag("wake") || ctx.BoolFlag("home"), "home": ctx.BoolFlag("home"), "actor": ctx.Flag("actor")}, "Device capture")
		}),
		command("screen", "Wake, sleep, or prepare a device and verify its reported state", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "exact device id or unique name"}}, Flags: []cliapp.Flag{{Name: "operation", Required: true, Description: "wake, sleep, or ready"}, {Name: "auth-profile", Description: "authentication profile for ready when locked"}, {Name: "home", Bool: true, Description: "request Home after ready; may change the foreground application"}, {Name: "actor", Default: "cli", Description: "audit actor"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/screen", map[string]any{"operation": ctx.Flag("operation"), "auth_profile_id": ctx.Flag("auth-profile"), "home": ctx.BoolFlag("home"), "actor": ctx.Flag("actor")}, "Screen operation")
		}),
		command("volume", "Execute a semantic volume operation with owned lease and honest verification", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "logical device id or name"}}, Flags: []cliapp.Flag{{Name: "goal", Description: "for example: turn down by 50%"}, {Name: "operation", Description: "relative, absolute, mute, or directional"}, {Name: "value", Description: "typed value from 0 to 1"}, {Name: "direction", Description: "up or down"}, {Name: "verification-policy", Default: "physical_output", Description: "physical_output or receiver_volume"}, {Name: "operation-id", Description: "stable id for a bounded retry"}, {Name: "actor", Default: "cli", Description: "audit actor"}}}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"device": ctx.Positional("id"), "actor": ctx.Flag("actor"), "goal": ctx.Flag("goal"), "operation": ctx.Flag("operation"), "direction": ctx.Flag("direction"), "verification_policy": ctx.Flag("verification-policy"), "operation_id": ctx.Flag("operation-id")}
			if raw := ctx.Flag("value"); raw != "" {
				value, err := strconv.ParseFloat(raw, 64)
				if err != nil {
					return fmt.Errorf("value must be numeric")
				}
				body["value"] = value
			}
			return post(ctx, core, "/devices/"+ctx.Positional("id")+"/volume", body, "Semantic volume operation")
		}),
		command("discover", "Search the selected device transports", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "scope", Default: "nearby", Description: "nearby (browse only), android, google-tv, ios, ios-simulator, desktop, home-assistant, or all (includes Bridge and saved wireless routes)"},
			{Name: "device-id", Description: "only enroll this TV or Cast ID from a nearby search (with --scope google-tv)"},
			{Name: "service", Description: "DNS-SD type to search, repeatable"},
			{Name: "timeout-seconds", Default: "10", Description: "bounded browse window"},
		}}, func(ctx cliapp.RunContext) error {
			timeout, err := strconv.Atoi(ctx.Flag("timeout-seconds"))
			if err != nil || timeout < 1 || timeout > 30 {
				return fmt.Errorf("timeout-seconds must be between 1 and 30")
			}
			return post(ctx, core, "/devices/discover", map[string]any{"scope": ctx.Flag("scope"), "device_id": ctx.Flag("device-id"), "timeout_seconds": timeout, "services": ctx.FlagValues("service")}, "Device discovery")
		}),
		command("pair", "Pair an Android TV Remote using the code shown after the prompt opens", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}},
			Flags:       []cliapp.Flag{{Name: "pin-stdin", Bool: true, Description: "read the television code from standard input after the handshake"}},
		}, func(ctx cliapp.RunContext) error {
			if !ctx.BoolFlag("pin-stdin") {
				return fmt.Errorf("use --pin-stdin to open the pairing prompt and enter the code from the television")
			}
			return pairInteractive(ctx, core, ctx.Positional("id"), os.Stdin, os.Stderr)
		}),
		command("merge", "Merge two device identities under an owner-asserted hardware claim", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "canonical device id"}, {Name: "member", Required: true, Description: "device identity to merge"}}, Flags: []cliapp.Flag{{Name: "claim", Required: true, Description: "claim such as cast-id=receiver-id"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/"+ctx.Positional("id")+"/merge", map[string]string{"member_id": ctx.Positional("member"), "claim": ctx.Flag("claim")}, "Device identities merged")
		}),
		command("split", "Split a previously merged device identity", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "merged canonical device id"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/"+ctx.Positional("id")+"/split", nil, "Device identity split")
		}),
		actuateCommand(core),
		command("app", "Run one lease-owned app lifecycle operation", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{{Name: "operation", Required: true, Description: "performance-state, app-status, process-state, foreground-state, accessibility-state, package-enabled-set, home-state, home-set, launch, focus, close, minimize, restore, stop, uninstall, clear-data, grant-permission, revoke-permission, package-state, or read-only package-signing-state (signer and installed base APK digest)"}, {Name: "package", Required: true, Description: "fully-qualified package identity"}, {Name: "permission", Description: "permission for grant or revoke"}, {Name: "value", Description: "bounded operation value"}, {Name: "expected-value", Description: "expected previous setting for package-enabled-set"}, {Name: "lease", Required: true, Description: "held lease token"}, {Name: "actor", Default: "cli", Description: "audit actor"}, {Name: "confirmed", Bool: true, Description: "explicitly confirm the lifecycle side effect"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/"+ctx.Positional("id")+"/apps", map[string]any{"operation": ctx.Flag("operation"), "package": ctx.Flag("package"), "permission": ctx.Flag("permission"), "value": ctx.Flag("value"), "expected_value": ctx.Flag("expected-value"), "lease_token": ctx.Flag("lease"), "actor": ctx.Flag("actor"), "confirmed": ctx.BoolFlag("confirmed")}, "App lifecycle")
		}),
		command("watch", "Print state changes until interrupted", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}}, func(ctx cliapp.RunContext) error {
			return watchDevice(ctx, core, ctx.Positional("id"))
		}),
		command("follow", "Stream selected observation modalities live until interrupted (default state; add semantics for the accessibility tree, logs with --package for an application log, property for a TV/receiver's app, or console/network for a debug-enabled WebView or browser's console and requests)", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}, Flags: []cliapp.Flag{
			{Name: "modality", Repeated: true, Description: "observation modality to follow; repeat for several (default state)"},
			{Name: "interval-ms", Default: "1000", Description: "poll interval for polled modalities, 250 to 60000"},
			{Name: "package", Description: "exact Android package the logs modality follows"},
			{Name: "cdp", Description: "loopback CDP endpoint (ws://... or http://...) the console/network modalities follow; defaults to the device's attached WebView or a discovered local desktop browser session"},
		}}, func(ctx cliapp.RunContext) error {
			return followObservations(ctx, core, ctx.Positional("id"), ctx.FlagValues("modality"), ctx.Flag("interval-ms"), ctx.Flag("package"), ctx.Flag("cdp"))
		}),
		command("connect", "Show the guided onboarding ladder", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "kind", Required: true, Description: "android, ios (physical iPhone), ios-simulator, or google-tv"}, {Name: "watch", Bool: true, Description: "re-probe until all onboarding rungs are available or the watch window expires"}, {Name: "watch-seconds", Default: "30", Description: "maximum live re-probe window when --watch is set"}}}, func(ctx cliapp.RunContext) error {
			return connect(ctx, core)
		}),
		command("forget", "Forget a retained device identity", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodDelete, "/devices/"+ctx.Positional("id"), nil, nil)
			if e != nil {
				return e
			}
			if len(b) == 0 {
				b, _ = json.Marshal(map[string]any{"device_id": ctx.Positional("id"), "forgotten": true})
			}
			return emit(ctx, b, "Device forgotten")
		}),
		command("onboard-network", "Onboard a directly-addressable network ADB endpoint (TV/box, classic TCP 5555 or Wireless Debugging/TLS)", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "endpoint", Required: true, Description: "host:port of the ADB endpoint (e.g. 192.0.2.25:5555)"}, {Name: "attach-to", Description: "existing device id (for example the Cast TV) that this ADB endpoint belongs to; folds ADB in as another transport of the same device"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/onboard-network", map[string]string{"endpoint": ctx.Flag("endpoint"), "attach_to": ctx.Flag("attach-to")}, "Network device onboarding")
		}),
		command("pair-wireless", "Pair an Android phone's Wireless debugging using the six-digit code shown on the phone", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "code", Required: true, Description: "six-digit code under Pair device with pairing code"}, {Name: "endpoint", Description: "pairing host:port; discovered over mDNS when omitted"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/pair-wireless", map[string]string{"code": ctx.Flag("code"), "endpoint": ctx.Flag("endpoint")}, "Android wireless pairing")
		}),
		command("promote", "Promote an onboarded Android device to wireless ADB", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "USB-onboarded device id"}}, Flags: []cliapp.Flag{{Name: "transport", Required: true, Description: "wireless"}}}, func(ctx cliapp.RunContext) error {
			if ctx.Flag("transport") != "wireless" {
				return fmt.Errorf("transport must be wireless")
			}
			return post(ctx, core, "/devices/"+ctx.Positional("id")+"/promote", map[string]string{"transport": "wireless"}, "Device transport promotion")
		}),
		command("reconnect", "Reconnect one saved device", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}}}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/devices/"+url.PathEscape(ctx.Positional("id"))+"/reconnect", struct{}{}, "Device reconnect")
		}),
	}...)}
}

func actuateCommand(core *cliapp.ScenarioApp) cliapp.Command {
	cmd := command("actuate", "Send one direct lease-owned device command", cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "device id"}},
		Flags: []cliapp.Flag{
			{Name: "key", Description: "key name such as DPAD_DOWN"},
			{Name: "text", Description: "text input"},
			{Name: "media", Description: "media action"},
			{Name: "property", Description: "property name"},
			{Name: "value", Description: "property or media value"},
			{Name: "value-json", Description: "property or media value as JSON (preserves booleans and numbers)"},
			{Name: "transport", Description: "transport profile"},
			{Name: "lease", Required: true, Description: "held lease token"},
			{Name: "actor", Default: "cli", Description: "audit actor"},
			{Name: "repeat", Default: "1", Description: "bounded repeat count for a key"},
		},
	}, func(ctx cliapp.RunContext) error {
		repeat, err := strconv.Atoi(ctx.Flag("repeat"))
		if err != nil || repeat < 1 || repeat > 10 {
			return fmt.Errorf("repeat must be between 1 and 10")
		}
		if ctx.Flag("value") != "" && ctx.Flag("value-json") != "" {
			return fmt.Errorf("use either --value or --value-json, not both")
		}
		body := map[string]any{"actor": ctx.Flag("actor"), "lease_token": ctx.Flag("lease"), "repeat": repeat}
		for _, key := range []string{"key", "text", "media", "property", "transport"} {
			if value := ctx.Flag(key); value != "" {
				body[key] = value
			}
		}
		if raw := ctx.Flag("value-json"); raw != "" {
			var value any
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				return fmt.Errorf("value-json must be valid JSON: %w", err)
			}
			body["value"] = value
		} else if value := ctx.Flag("value"); value != "" {
			body["value"] = value
		}
		return post(ctx, core, "/devices/"+ctx.Positional("id")+"/actuate", body, "Device actuation")
	})
	cmd.SkipHealthProbe = true
	return cmd
}

func readPairingPIN(reader io.Reader, prompt io.Writer) (string, error) {
	if _, err := fmt.Fprint(prompt, "Enter the six-character hexadecimal pairing code shown on the television, then press Enter: "); err != nil {
		return "", fmt.Errorf("write PIN prompt: %w", err)
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64), 64)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", fmt.Errorf("read PIN from stdin: %w", err)
		}
		return "", fmt.Errorf("read PIN from stdin: no PIN provided")
	}
	pin := strings.TrimSpace(scanner.Text())
	if len(pin) != 6 || strings.Trim(pin, "0123456789abcdefABCDEF") != "" {
		return "", fmt.Errorf("pairing code must contain exactly six hexadecimal characters")
	}
	return pin, nil
}

func pairInteractive(ctx cliapp.RunContext, core *cliapp.ScenarioApp, deviceID string, reader io.Reader, prompt io.Writer) error {
	base := "/devices/" + url.PathEscape(deviceID) + "/pair/"
	startBody, err := core.Request(http.MethodPost, base+"start", nil, []byte(`{}`))
	if err != nil {
		return err
	}
	var started struct {
		PairingID string `json:"pairing_id"`
	}
	if err := json.Unmarshal(startBody, &started); err != nil || strings.TrimSpace(started.PairingID) == "" {
		return fmt.Errorf("pairing start returned no session")
	}
	completed := false
	defer func() {
		if !completed {
			request, _ := json.Marshal(map[string]string{"pairing_id": started.PairingID})
			_, _ = core.Request(http.MethodPost, base+"cancel", nil, request)
		}
	}()
	pin, err := readPairingPIN(reader, prompt)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]string{"pairing_id": started.PairingID, "pin": pin})
	if err != nil {
		return fmt.Errorf("encode pairing completion: %w", err)
	}
	response, err := core.Request(http.MethodPost, base+"complete", nil, body)
	clear(body)
	if err != nil {
		return err
	}
	completed = true
	return emit(ctx, response, "Device paired")
}

func StrategyGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "strategy", Description: "Inspect and verify control strategies", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("list", "List every strategy and its probed disposition", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "full", Bool: true, Description: "print the complete declaration with every capability probe"}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/strategies", nil, nil)
			if e != nil {
				return e
			}
			if ctx.BoolFlag("full") {
				return emit(ctx, b, "Strategies")
			}
			compact, e := compactStrategiesAt(b)
			if e != nil {
				return e
			}
			return emitValue(ctx, compact, "Strategies")
		}),
		command("verify", "Run the fixed conformance suite", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "strategy id"}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/strategies/"+ctx.Positional("id")+"/verify", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Conformance")
		}),
		command("placement", "Show where each strategy can run: substrate candidates and any gap", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: false, Description: "limit to one strategy id"}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/strategies", nil, nil)
			if e != nil {
				return e
			}
			plan, e := placementPlanAt(b, ctx.Positional("id"))
			if e != nil {
				return e
			}
			return emitValue(ctx, plan, "Placement")
		}),
		command("steps", "List the native step kinds a flow may use and what each requires", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/operations", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Step kinds")
		}),
		command("observations", "List the observation modalities, what each requires, and how to acquire it", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/observations", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Observation modalities")
		}),
		command("components", "Show declared host components resolved for this machine, with artifacts, readiness and guided actions", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "verify", Bool: true, Description: "run each resolved component's health probe"}}}, func(ctx cliapp.RunContext) error {
			path := "/components"
			if ctx.BoolFlag("verify") {
				path += "?verify=1"
			}
			b, e := core.Request(http.MethodGet, path, nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Host components")
		}),
		command("component-action", "Run a declared host-component action: verify, install, update or repair", cliapp.ArgSchema{Positionals: []cliapp.Positional{
			{Name: "component", Required: true, Description: "declared component name (adb, ffmpeg or ffprobe)"},
			{Name: "action", Required: true, Description: "declared action id for that component, for example verify.adb or install.android-sdk"},
		}}, func(ctx cliapp.RunContext) error {
			path := "/components/" + url.PathEscape(ctx.Positional("component")) + "/actions/" + url.PathEscape(ctx.Positional("action"))
			b, e := core.Request(http.MethodPost, path, nil, []byte("{}"))
			if e != nil {
				return e
			}
			return emit(ctx, b, "Component action")
		}),
		command("actions", "List shared onboarding and component action specs with instructions and verification", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/actions", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Action catalog")
		}),
		command("storage-catalog", "Query the declared known-application storage catalog and its live-reloaded operator overlay", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/app-storage/catalog", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Application storage catalog")
		}),
		command("matrix", "Show which transport can do each capability and step kind", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/strategies", nil, nil)
			if e != nil {
				return e
			}
			matrix, e := capabilityMatrixAt(b)
			if e != nil {
				return e
			}
			return emitValue(ctx, matrix, "Capability matrix")
		}),
	}}
}

// SubstrateGroup reads the canonical execution-substrate model for this host:
// the catalogue, the live probe, the machine profile and the providers linked
// into the API process, plus a per-substrate doctor. Read-only.
func SubstrateGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "substrate", Description: "Inspect the execution-substrate model for this machine", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("report", "Report the substrate catalogue, host probe, machine profile and linked providers", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/substrates", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Substrates")
		}),
		command("doctor", "Per-substrate readiness with a named remedy for every gap", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/substrates/doctor", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Substrate doctor")
		}),
	}}
}

// FleetGroup runs typed device-control verbs on trusted nodes through the
// Bridge dispatch gate. Bridge owns node trust, the verb allowlist and the
// node's scopes; Device Control owns lease semantics.
func FleetGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "fleet", Description: "Run device work on trusted fleet nodes", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("nodes", "List fleet nodes and the execution substrates each offers", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/fleet/nodes", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Fleet nodes")
		}),
		command("devices", "List each node's device inventory (local host and trusted fleet)", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/fleet/devices", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Fleet devices")
		}),
		command("dispatch", "Run a device-control verb on a trusted node through the Bridge dispatch gate", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "node", Description: "target node id (omit to use the device's host node)"},
			{Name: "verb", Required: true, Description: "device-control verb, for example 'device screenshot'"},
			{Name: "arg", Repeated: true, Description: "a typed verb argument; repeat for each"},
			{Name: "device", Description: "device id for a device-scoped verb; also resolves the host node when --node is omitted"},
			{Name: "lease-token", Description: "lease token authorizing the device scope"},
			{Name: "timeout-seconds", Description: "wall-clock budget; 0 uses the Bridge default"},
			{Name: "request-id", Description: "idempotency key; reusing it returns the earlier run"},
		}}, func(ctx cliapp.RunContext) error {
			node, device := ctx.Flag("node"), ctx.Flag("device")
			if node == "" && device == "" {
				return fmt.Errorf("provide --node, or --device to resolve the device's host node")
			}
			body := map[string]any{"verb": ctx.Flag("verb")}
			if node != "" {
				body["node_id"] = node
			}
			if args := ctx.FlagValues("arg"); len(args) > 0 {
				body["args"] = args
			}
			if device != "" {
				body["device_id"] = device
			}
			if value := ctx.Flag("lease-token"); value != "" {
				body["lease_token"] = value
			}
			if value := ctx.Flag("timeout-seconds"); value != "" {
				seconds, err := strconv.Atoi(value)
				if err != nil || seconds < 0 {
					return fmt.Errorf("timeout-seconds must be a non-negative integer")
				}
				body["timeout_seconds"] = seconds
			}
			if value := ctx.Flag("request-id"); value != "" {
				body["request_id"] = value
			}
			return post(ctx, core, "/fleet/dispatch", body, "Fleet dispatch")
		}),
		command("device-state", "Read a device's live state from the node that hosts it", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "device", Required: true, Description: "device id hosted on a trusted node"}},
			Flags: []cliapp.Flag{
				{Name: "lease-token", Required: true, Description: "held lease token authorizing the read"},
				{Name: "actor", Default: "cli", Description: "lease actor"},
			},
		}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"device_id": ctx.Positional("device"), "lease_token": ctx.Flag("lease-token"), "actor": ctx.Flag("actor")}
			return post(ctx, core, "/fleet/device-state", body, "Remote device state")
		}),
		command("artifact", "Fetch the bytes a dispatched run produced", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "ref", Required: true, Description: "artifact ref from a dispatched run"}},
			Flags:       []cliapp.Flag{{Name: "out", Description: "write the bytes to this file instead of stdout"}},
		}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/fleet/artifact?ref="+url.QueryEscape(ctx.Positional("ref")), nil, nil)
			if e != nil {
				return e
			}
			if out := ctx.Flag("out"); out != "" {
				return os.WriteFile(out, b, 0o644)
			}
			_, e = ctx.Stdout().Write(b)
			return e
		}),
	}}
}

func SessionGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "session", Aliases: []string{"lease"}, Description: "Manage exclusive device leases", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("list", "List live sessions and lease expiry", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/sessions", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Sessions")
		}),
		command("acquire", "Acquire an exclusive device lease", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "device", Required: true, Description: "device id"}, {Name: "actor", Required: true, Description: "audit actor"}, {Name: "ttl-seconds", Default: "300", Description: "lease duration"}}}, func(ctx cliapp.RunContext) error {
			ttl, err := strconv.Atoi(ctx.Flag("ttl-seconds"))
			if err != nil || ttl <= 0 {
				return fmt.Errorf("ttl-seconds must be a positive integer")
			}
			return post(ctx, core, "/sessions/acquire", map[string]any{"device_id": ctx.Flag("device"), "actor": ctx.Flag("actor"), "ttl_seconds": ttl}, "Session")
		}),
		command("kill", "Immediately kill a live session", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "session id"}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodPost, "/sessions/"+ctx.Positional("id")+"/kill", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Session killed")
		}),
		command("release", "Release a live session", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "session id"}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodPost, "/sessions/"+ctx.Positional("id")+"/release", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Session released")
		}),
	}}
}

func FlowGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "flow", Description: "Validate and run bounded device flows", NeedsAPI: true, Subcommands: append(savedFlowCommands(core), []cliapp.Command{
		command("validate", "Validate a flow before taking a lease", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "file", Required: true, Description: "flow JSON file"}, {Name: "strategy", Required: true, Description: "strategy or device id"}, {Name: "baseline-id"}, {Name: "expected-version"}, {Name: "require-assertion", Bool: true}}}, func(ctx cliapp.RunContext) error { return validateLibraryCandidate(ctx, core) }),
		command("run", "Run a flow with chaptered evidence", cliapp.ArgSchema{Flags: append([]cliapp.Flag{{Name: "file", Description: "flow JSON file"}, {Name: "encoded-flow", Description: "base64url flow JSON for a dispatched node operation"}, {Name: "bundle-out", Description: "write a self-contained result and evidence bundle for a remote dispatcher"}, {Name: "step-hook-url", Description: "node-only internal session batch step-hook endpoint"}, {Name: "step-hook-token", Description: "node-only internal session batch step-hook token"}, {Name: "device", Required: true, Description: "device id"}, {Name: "actor", Default: "cli", Description: "audit actor"}, {Name: "lease", Description: "held lease token"}, {Name: "transport", Description: "override the flow or device's selected transport"}, {Name: "confirmed", Bool: true, Description: "explicitly confirm verified artifact installation in this run"}}, routeCaptureFlags...)}, func(ctx cliapp.RunContext) error { return flowRequest(ctx, core, "/flows/run", true) }),
		command("export", "Export a completed run as a replayable flow", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "run-id", Required: true, Description: "completed run id"}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/flows/"+ctx.Positional("run-id")+"/export", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Flow export")
		}),
		command("runs", "List completed process-local run IDs (not an admission fence)", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/flows/runs", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Live flow runs")
		}),
		command("forget", "Forget one process-local run cache entry; preserved copies and evidence may remain", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "run-id", Required: true}}, Flags: []cliapp.Flag{{Name: "confirm-cache-only", Bool: true, Description: "acknowledge that only the volatile run cache is removed"}}}, func(ctx cliapp.RunContext) error {
			if !ctx.BoolFlag("confirm-cache-only") {
				return fmt.Errorf("this removes only the process-local run cache; pass --confirm-cache-only to acknowledge retained/saved copies and evidence may remain")
			}
			body := map[string]any{"acknowledge_volatile_cache_only": true}
			b, err := core.Request(http.MethodDelete, "/flows/runs/"+ctx.Positional("run-id")+"/cache", nil, body)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Run cache forgotten")
		}),
		command("retained", "List explicitly retained run IDs", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/flows/retained", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Retained flow runs")
		}),
		command("retain", "Retain full flow and result, including potentially private text; deletion excludes cache, artifacts and backups", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "run-id", Required: true}}, Flags: []cliapp.Flag{{Name: "confirm-sensitive", Bool: true, Description: "acknowledge private flow/result persistence and deletion limits"}, {Name: "expires-at", Required: true, Description: "future RFC3339 expiry timestamp"}}}, func(ctx cliapp.RunContext) error {
			if !ctx.BoolFlag("confirm-sensitive") {
				return fmt.Errorf("retention stores full flow and result; pass --confirm-sensitive to acknowledge private data and deletion limits")
			}
			body := map[string]any{"acknowledge_sensitive": true, "expires_at": ctx.Flag("expires-at")}
			b, err := core.Request(http.MethodPost, "/flows/"+ctx.Positional("run-id")+"/retained", nil, body)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Run retained")
		}),
		command("retained-get", "Read a retained run and its flow definition", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "run-id", Required: true}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/flows/"+ctx.Positional("run-id")+"/retained", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Retained run")
		}),
		command("retained-delete", "Delete a retained run record", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "run-id", Required: true}}}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodDelete, "/flows/"+ctx.Positional("run-id")+"/retained", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Retained run deleted")
		}),
	}...)}
}

func AuditGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return auditGroupWithClock(core, time.Now)
}

func auditGroupWithClock(core *cliapp.ScenarioApp, now func() time.Time) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "audit", Description: "Review device verb audit records", NeedsAPI: true, Subcommands: []cliapp.Command{command("list", "List audit records, newest first when filtered", cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "device", Description: "Only records for this device id"},
		{Name: "actor", Description: "Only records by this actor"},
		{Name: "since", Description: "Only records created at or after this RFC 3339 time or this long ago (e.g. 15m)"},
		{Name: "limit", Description: "Keep only the newest N matching records"},
	}}, func(ctx cliapp.RunContext) error {
		filter, err := parseAuditFilter(ctx.Flag("device"), ctx.Flag("actor"), ctx.Flag("since"), ctx.Flag("limit"), now())
		if err != nil {
			return err
		}
		b, e := core.Request(http.MethodGet, "/evidence/audit", nil, nil)
		if e != nil {
			return e
		}
		if filter.active() {
			if b, e = filter.apply(b); e != nil {
				return e
			}
		}
		return emit(ctx, b, "Audit")
	})}}
}

func agentStartCommand(core *cliapp.ScenarioApp) cliapp.Command {
	httpClient := cliapp.NewRelativeConnectHTTPClient(core)
	client := agentsconnect.NewAgentServiceClient(httpClient, "")
	command := cliapp.Command{
		Name: "start", Description: "Start a bounded agent run through Device Control's typed owner API",
		Architecture: cliapp.CommandArchitecture{Primitive: cliapp.PrimitiveProtoMutation},
		Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "goal", Required: true, Description: "goal"},
			{Name: "device", Required: true, Description: "exact device id"},
			{Name: "actor", Default: "cli", Description: "audit actor"},
			{Name: "skill-available", Bool: true, Description: "confirm the device-control skill is available"},
			{Name: "dry-run", Bool: true, Description: "plan without actuating"},
			{Name: "ai-source", Default: "local", Values: []string{"local", "own-key", "vrooli-credits"}, Description: "inference source: local, own-key, or vrooli-credits"},
			{Name: "planning-mode", Default: "automatic", Values: []string{"automatic", "direct", "decide_accurate_controller"}, Description: "validated planning route"},
			{Name: "max-iterations", Default: "8", Description: "run iteration ceiling (1-8)"},
			{Name: "max-duration-ms", Default: "90000", Description: "run time ceiling in milliseconds (1-90000)"},
			{Name: "expect-selected", Description: "independently verify this exact control is selected"},
			{Name: "expect-text", Description: "independently verify this exact visible semantic text"},
			{Name: "expect-foreground-package", Description: "independently verify this exact package is foreground"},
			{Name: "expect-screen-state", Description: "independently verify screen power state (on or off)"},
		}},
	}
	return command.WithPrimitive(cliapp.ProtoMutation(
		func(ctx cliapp.OperationContext) (*agentsv1.StartAgentResponse, error) {
			maxIterations, err := strconv.Atoi(ctx.Flag("max-iterations"))
			if err != nil {
				return nil, fmt.Errorf("--max-iterations must be an integer: %w", err)
			}
			maxDurationMS, err := strconv.Atoi(ctx.Flag("max-duration-ms"))
			if err != nil {
				return nil, fmt.Errorf("--max-duration-ms must be an integer: %w", err)
			}
			request := connectrpc.NewRequest(&agentsv1.StartAgentRequest{
				Goal: ctx.Flag("goal"), DeviceId: ctx.Flag("device"), Actor: ctx.Flag("actor"),
				SkillAvailable: ctx.BoolFlag("skill-available"), DryRun: ctx.BoolFlag("dry-run"),
				ExpectSelected: ctx.Flag("expect-selected"), ExpectText: ctx.Flag("expect-text"),
				ExpectForegroundPackage: ctx.Flag("expect-foreground-package"),
				ExpectScreenState:       ctx.Flag("expect-screen-state"), AiSource: ctx.Flag("ai-source"),
				PlanningMode:  ctx.Flag("planning-mode"),
				MaxIterations: int32(maxIterations), MaxDurationMs: int32(maxDurationMS),
			})
			if err := setAgentInferenceHeaders(request.Header()); err != nil {
				return nil, err
			}
			response, err := client.StartAgent(context.Background(), request)
			if err != nil {
				return nil, cliapp.WrapAPIError("start Device Control agent", err, nil)
			}
			return response.Msg, nil
		},
		func(_ cliapp.OperationContext, response *agentsv1.StartAgentResponse) cliapp.MutationReport {
			agent := response.GetAgent().AsMap()
			return cliapp.MutationReport{
				Result: []string{fmt.Sprintf("Agent run %s finished with state %s; independently verified goal: %t.",
					fmt.Sprint(agent["id"]), fmt.Sprint(agent["state"]), agent["goal_verified"] == true)},
				Changes: []string{fmt.Sprintf("%v planner calls, %v action attempts, %v action completions, %v ms.",
					agent["planner_calls"], agent["action_attempts"], agent["action_completions"], agent["duration_ms"])},
			}
		},
	))
}

func setAgentInferenceHeaders(header http.Header) error {
	if aiToken := strings.TrimSpace(os.Getenv("VROOLI_AI_AUTH_TOKEN")); aiToken != "" {
		if strings.ContainsAny(aiToken, "\r\n") {
			return fmt.Errorf("VROOLI_AI_AUTH_TOKEN must be a single token")
		}
		parts := strings.Fields(aiToken)
		if len(parts) == 1 {
			header.Set("X-Vrooli-AI-Caller-Authorization", "Bearer "+parts[0])
		} else if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			header.Set("X-Vrooli-AI-Caller-Authorization", "Bearer "+parts[1])
		} else {
			return fmt.Errorf("VROOLI_AI_AUTH_TOKEN must contain one token, optionally prefixed by Bearer")
		}
	}
	if receipt := strings.TrimSpace(os.Getenv("VROOLI_AI_CONSENT_GRANT")); receipt != "" {
		header.Set("X-Vrooli-AI-Consent-Grant", receipt)
	}
	return nil
}

func AgentGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "agent", Description: "Start a clean Android emulator, operate a shared target or run a device agent", NeedsAPI: true, Subcommands: append(workspaceAgentCommands(core, cliutil.ResolveWorkspaceTargetCredential), []cliapp.Command{
		agentStartCommand(core),
		command("abort", "Abort an active agent run", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodPost, "/agents/"+ctx.Positional("id")+"/abort", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Agent aborted")
		}),
		command("promote", "Promote a passing, evidence-backed agent run", cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "id", Required: true}}}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodPost, "/agents/"+ctx.Positional("id")+"/promote", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Agent promoted")
		}),
	}...)}
}

func ConformanceGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "conformance", Description: "Run governed physical-device conformance plans", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("plan", "Show the Android device capability self-test chapters", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, e := core.Request(http.MethodGet, "/conformance/android", nil, nil)
			if e != nil {
				return e
			}
			return emit(ctx, b, "Android conformance plan")
		}),
		command("run", "Run the Android device capability self-test", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "device", Required: true, Description: "device id"}, {Name: "actor", Default: "cli", Description: "audit actor"}, {Name: "lease", Description: "held lease token"}}}, func(ctx cliapp.RunContext) error {
			body := map[string]any{"device_id": ctx.Flag("device"), "actor": ctx.Flag("actor")}
			if lease := ctx.Flag("lease"); lease != "" {
				body["lease_token"] = lease
			}
			return post(ctx, core, "/conformance/android/run", body, "Android conformance")
		}),
	}}
}

func command(name, description string, args cliapp.ArgSchema, run func(cliapp.RunContext) error) cliapp.Command {
	return cliapp.Command{Name: name, Description: description, NeedsAPI: true, Args: args, RunCtx: run}
}

func post(ctx cliapp.RunContext, core *cliapp.ScenarioApp, path string, value any, title string) error {
	body, _ := json.Marshal(value)
	b, e := core.Request(http.MethodPost, path, nil, body)
	if e != nil {
		return e
	}
	return emit(ctx, b, title)
}

func put(ctx cliapp.RunContext, core *cliapp.ScenarioApp, path string, value any, title string) error {
	body, _ := json.Marshal(value)
	b, e := core.Request(http.MethodPut, path, nil, body)
	if e != nil {
		return e
	}
	return emit(ctx, b, title)
}

const onboardingProbeInterval = 100 * time.Millisecond

func connect(ctx cliapp.RunContext, core *cliapp.ScenarioApp) error {
	kind := ctx.Flag("kind")
	if !ctx.BoolFlag("watch") {
		return post(ctx, core, "/devices/connect", map[string]string{"kind": kind}, "Onboarding")
	}

	seconds, err := strconv.Atoi(ctx.Flag("watch-seconds"))
	if err != nil || seconds <= 0 {
		return fmt.Errorf("watch-seconds must be a positive integer")
	}

	deadline := time.NewTimer(time.Duration(seconds) * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(onboardingProbeInterval)
	defer ticker.Stop()
	previous := map[string]string{}
	transitions := make([]map[string]string, 0)

	for {
		body, requestErr := core.Request(http.MethodPost, "/devices/connect", nil, map[string]string{"kind": kind})
		if requestErr != nil {
			return requestErr
		}
		current := onboardingStatuses(body)
		for id, status := range current {
			if old, ok := previous[id]; ok && old != status {
				transitions = append(transitions, map[string]string{"rung": id, "from": old, "to": status})
			}
		}
		previous = current
		if onboardingReady(body) {
			return emit(ctx, addOnboardingTransitions(body, transitions), "Onboarding")
		}
		select {
		case <-deadline.C:
			return emit(ctx, addOnboardingTransitions(body, transitions), "Onboarding")
		case <-ticker.C:
		}
	}
}

func onboardingStatuses(body []byte) map[string]string {
	var report struct {
		Rungs []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"rungs"`
	}
	if err := json.Unmarshal(body, &report); err != nil {
		return map[string]string{}
	}
	statuses := make(map[string]string, len(report.Rungs))
	for _, rung := range report.Rungs {
		statuses[rung.ID] = rung.Status
	}
	return statuses
}

func addOnboardingTransitions(body []byte, transitions []map[string]string) []byte {
	var value map[string]any
	if err := json.Unmarshal(body, &value); err != nil {
		return body
	}
	value["transitions"] = transitions
	out, err := json.Marshal(value)
	if err != nil {
		return body
	}
	return out
}

func onboardingReady(body []byte) bool {
	var report struct {
		Rungs []struct {
			Status string `json:"status"`
		} `json:"rungs"`
	}
	if err := json.Unmarshal(body, &report); err != nil || len(report.Rungs) == 0 {
		return false
	}
	for _, rung := range report.Rungs {
		if rung.Status != "available" {
			return false
		}
	}
	return true
}

func flowRequest(ctx cliapp.RunContext, core *cliapp.ScenarioApp, path string, run bool) error {
	filePath, encoded := strings.TrimSpace(ctx.Flag("file")), strings.TrimSpace(ctx.Flag("encoded-flow"))
	if (filePath == "") == (encoded == "") {
		return fmt.Errorf("use exactly one of --file or --encoded-flow")
	}
	var raw []byte
	var e error
	if filePath != "" {
		raw, e = os.ReadFile(filePath)
		if e != nil {
			return fmt.Errorf("read flow: %w", e)
		}
	} else {
		raw, e = base64.RawURLEncoding.DecodeString(encoded)
		if e != nil || len(raw) > flowbundle.MaxFlowJSONBytes {
			if e != nil {
				return fmt.Errorf("decode encoded flow: %w", e)
			}
			return fmt.Errorf("encoded flow exceeds %d bytes", flowbundle.MaxFlowJSONBytes)
		}
	}
	var flow json.RawMessage
	if e = json.Unmarshal(raw, &flow); e != nil {
		return fmt.Errorf("parse flow: %w", e)
	}
	body := map[string]any{"flow": json.RawMessage(flow)}
	if run && ctx.Flag("transport") != "" {
		var definition map[string]any
		if e = json.Unmarshal(raw, &definition); e != nil {
			return fmt.Errorf("parse flow definition: %w", e)
		}
		definition["transport"] = ctx.Flag("transport")
		flow, e = json.Marshal(definition)
		if e != nil {
			return fmt.Errorf("encode flow definition: %w", e)
		}
		body["flow"] = json.RawMessage(flow)
	}
	if run {
		body["device_id"] = ctx.Flag("device")
		body["actor"] = ctx.Flag("actor")
		body["confirmed"] = ctx.BoolFlag("confirmed")
		if lease := ctx.Flag("lease"); lease != "" {
			body["lease_token"] = lease
		}
		hookURL, hookToken := strings.TrimSpace(ctx.Flag("step-hook-url")), strings.TrimSpace(ctx.Flag("step-hook-token"))
		if (hookURL == "") != (hookToken == "") {
			return fmt.Errorf("--step-hook-url and --step-hook-token must be provided together")
		}
		if hookURL != "" {
			body["step_hook"] = map[string]any{"url": hookURL, "token": hookToken}
		}
		route, routeErr := parseRouteCapture(ctx)
		if routeErr != nil {
			return routeErr
		}
		if route != nil {
			body["route"] = route
		}
	} else {
		body["strategy_id"] = ctx.Flag("strategy")
	}
	if !run {
		return post(ctx, core, path, body, "Flow")
	}
	// A flow run legitimately lasts up to the five-minute flow contract, so it
	// must not inherit the CLI's ordinary 30-second request deadline. The
	// server's write timeout is that budget plus one minute for evidence.
	b, e := core.APIClient.WithTimeout(6*time.Minute).Request(http.MethodPost, core.APIPath(path), nil, body)
	if e != nil {
		return e
	}
	if out := strings.TrimSpace(ctx.Flag("bundle-out")); out != "" {
		if e := writeFlowBundle(ctx, core, b, out); e != nil {
			return e
		}
	}
	return emit(ctx, b, "Flow")
}

func watchDevice(ctx cliapp.RunContext, core *cliapp.ScenarioApp, deviceID string) error {
	return streamDeviceEvents(ctx, core, "/devices/"+url.PathEscape(deviceID)+"/events")
}

// followObservations streams the modality-selectable observation channel. The
// modality names are declared by the scenario; the server validates them and
// reports a selected-but-unavailable modality as an honest gap event.
func followObservations(ctx cliapp.RunContext, core *cliapp.ScenarioApp, deviceID string, modalities []string, intervalRaw, packageName, cdpEndpoint string) error {
	interval, err := strconv.Atoi(intervalRaw)
	if err != nil || interval < 250 || interval > 60000 {
		return fmt.Errorf("interval-ms must be between 250 and 60000")
	}
	query := url.Values{}
	for _, modality := range modalities {
		query.Add("modality", modality)
	}
	query.Set("interval_ms", strconv.Itoa(interval))
	if strings.TrimSpace(packageName) != "" {
		query.Set("package", packageName)
	}
	if strings.TrimSpace(cdpEndpoint) != "" {
		query.Set("cdp", cdpEndpoint)
	}
	return streamDeviceEvents(ctx, core, "/devices/"+url.PathEscape(deviceID)+"/stream?"+query.Encode())
}

// streamDeviceWrite posts one bounded write and prints each SSE data event,
// returning a non-zero error when the server reports an error event.
func streamDeviceWrite(ctx cliapp.RunContext, core *cliapp.ScenarioApp, path string, body []byte) error {
	watchCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	endpoint := strings.TrimRight(core.APIClient.BaseURL(), "/") + core.APIPath(path)
	req, err := http.NewRequestWithContext(watchCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create stream request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	core.HTTPClient.ApplyRequestHeaders(req)
	resp, err := (&http.Client{Transport: core.HTTPClient.Transport()}).Do(req)
	if err != nil {
		return fmt.Errorf("open stream: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("stream returned %s: %s", resp.Status, strings.TrimSpace(string(payload)))
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	var streamErr error
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		_, _ = fmt.Fprintln(ctx.Stdout(), payload)
		var event struct {
			Event   string `json:"event"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(payload), &event) == nil && event.Event == "error" {
			streamErr = fmt.Errorf("%s: %s", event.Code, event.Message)
		}
	}
	if err := scanner.Err(); err != nil && watchCtx.Err() == nil {
		return fmt.Errorf("read stream: %w", err)
	}
	return streamErr
}

// streamDeviceEvents opens a server-sent event stream at path and prints each
// data line until interrupted.
func streamDeviceEvents(ctx cliapp.RunContext, core *cliapp.ScenarioApp, path string) error {
	watchCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// APIClient.BaseURL is the unversioned configured root. APIPath applies
	// the scenario prefix exactly once for both root and already-versioned
	// --api-base values; APIBase may already contain the prefix and is not a
	// safe base for a manually streamed request.
	endpoint := strings.TrimRight(core.APIClient.BaseURL(), "/") + core.APIPath(path)
	req, err := http.NewRequestWithContext(watchCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("create stream request: %w", err)
	}
	core.HTTPClient.ApplyRequestHeaders(req)
	resp, err := (&http.Client{Transport: core.HTTPClient.Transport()}).Do(req)
	if err != nil {
		return fmt.Errorf("open stream: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("stream returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "data:") {
			_, _ = fmt.Fprintln(ctx.Stdout(), strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := scanner.Err(); err != nil && watchCtx.Err() == nil {
		return fmt.Errorf("read stream: %w", err)
	}
	return nil
}

// reportGoalRun prints a goal-run result and returns a non-zero error unless the
// command actually performed (or dry-ran) a deterministic route. A goal with no
// deterministic route is not a success: the caller must learn it needs bounded
// inference instead of believing the task ran.
func reportGoalRun(ctx cliapp.RunContext, raw []byte) error {
	if err := emit(ctx, raw, "Device goal run"); err != nil {
		return err
	}
	var result struct {
		Executed bool   `json:"executed"`
		Reason   string `json:"reason"`
		Plan     struct {
			NeedsObservation []string `json:"needs_observation"`
		} `json:"plan"`
		Run *struct {
			Disposition string `json:"disposition"`
			Chapters    []struct {
				Title   string `json:"title"`
				Message string `json:"message"`
			} `json:"chapters"`
		} `json:"run"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil
	}
	if !result.Executed {
		reason := result.Reason
		if reason == "" {
			reason = "no deterministic route matched"
		}
		if len(result.Plan.NeedsObservation) > 0 {
			reason += " after observing " + strings.Join(result.Plan.NeedsObservation, ", ")
		}
		return fmt.Errorf("goal not executed: %s; use device-control.do-task to spend bounded inference", reason)
	}
	if result.Run == nil || result.Run.Disposition == "passed" {
		return nil
	}
	detail := ""
	for _, chapter := range result.Run.Chapters {
		if chapter.Message != "" {
			detail = chapter.Title + ": " + chapter.Message
		}
	}
	if detail != "" {
		return fmt.Errorf("goal route %s (%s)", result.Run.Disposition, detail)
	}
	return fmt.Errorf("goal route %s", result.Run.Disposition)
}

func emit(ctx cliapp.RunContext, body []byte, title string) error {
	var value any
	if e := json.Unmarshal(body, &value); e != nil {
		value = map[string]any{"raw": string(body)}
	}
	if ctx.JSON() {
		return cliapp.PrintReportJSON(ctx.Stdout(), value)
	}
	pretty, _ := json.MarshalIndent(value, "", "  ")
	return ctx.RenderList(cliapp.ListReport{Summary: []string{title + " report"}, ResultsHeading: title, Results: []string{string(pretty)}})
}

var _ = strings.TrimSpace
