package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	"go.yaml.in/yaml/v3"
)

// BenchmarkGroup exposes the declarative benchmark catalog, the live
// playground and early-stopping experiments.
func BenchmarkGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	list := func(ctx cliapp.RunContext) error {
		b, err := core.Request(http.MethodGet, "/benchmarks", nil, nil)
		if err != nil {
			return err
		}
		var payload map[string]any
		if family, status := ctx.Flag("family"), ctx.Flag("status"); (family != "" || status != "") && json.Unmarshal(b, &payload) == nil {
			if items, ok := payload["benchmarks"].([]any); ok {
				filtered := make([]any, 0, len(items))
				for _, raw := range items {
					item, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					if family != "" && fmt.Sprint(item["family"]) != family {
						continue
					}
					if status != "" && fmt.Sprint(item["status"]) != status {
						continue
					}
					filtered = append(filtered, item)
				}
				payload["benchmarks"] = filtered
				b, _ = json.Marshal(payload)
			}
		}
		return emit(ctx, b, "Benchmarks")
	}
	create := func(ctx cliapp.RunContext, request map[string]any, title, path string) error {
		body, _ := json.Marshal(request)
		b, err := core.Request(http.MethodPost, path, nil, body)
		if err != nil {
			return err
		}
		if ctx.BoolFlag("no-watch") {
			return emit(ctx, b, title)
		}
		var created struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(b, &created); err != nil || created.ID == "" {
			return emit(ctx, b, title)
		}
		if err := streamDeviceEvents(ctx, core, "/benchmarks/experiments/"+created.ID+"/events"); err != nil {
			return err
		}
		final, err := core.Request(http.MethodGet, "/benchmarks/experiments/"+created.ID, nil, nil)
		if err != nil {
			return err
		}
		return emit(ctx, final, title)
	}
	policyFlags := []cliapp.Flag{
		{Name: "min-trials", Description: "minimum observations before target or halving decisions"},
		{Name: "max-trials", Description: "per-arm trial ceiling"},
		{Name: "round-trials", Description: "trials per arm per screening round"},
		{Name: "patience", Description: "consecutive rounds below target before stopping an arm"},
		{Name: "eta", Description: "successive-halving reduction factor"},
		{Name: "max-failures", Description: "stop an arm after this many failed/invalid trials"},
		{Name: "max-total-trials", Description: "whole-experiment trial budget"},
		{Name: "max-wall-ms", Description: "whole-experiment wall-clock budget"},
		{Name: "max-actions", Description: "whole-experiment action budget"},
		{Name: "target", Description: "override the benchmark primary-metric target"},
		{Name: "seed", Description: "deterministic trial-order seed"},
		{Name: "workers", Description: "concurrent worker slots across arms (1-16; default 1; each browser worker gets an isolated session)"},
	}
	workersFromFlags := func(ctx cliapp.RunContext) (int, error) {
		raw := strings.TrimSpace(ctx.Flag("workers"))
		if raw == "" {
			return 0, nil
		}
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 16 {
			return 0, fmt.Errorf("workers must be an integer between 1 and 16")
		}
		return parsed, nil
	}
	contextFlag := cliapp.Flag{Name: "context", Repeated: true, Description: "experiment context key=value (repeatable; e.g. platform=linux, app=chromium, task=planning)"}
	policyFromFlags := func(ctx cliapp.RunContext) map[string]any {
		policy := map[string]any{}
		for _, definition := range []struct{ flag, field string }{
			{"min-trials", "min_trials"}, {"max-trials", "max_trials"}, {"round-trials", "round_trials"},
			{"patience", "patience"}, {"max-failures", "max_failures"}, {"max-total-trials", "max_total_trials"},
			{"max-wall-ms", "max_wall_ms"}, {"max-actions", "max_actions"},
		} {
			if raw := strings.TrimSpace(ctx.Flag(definition.flag)); raw != "" {
				value, err := strconv.Atoi(raw)
				if err == nil {
					policy[definition.field] = value
				}
			}
		}
		for _, definition := range []struct{ flag, field string }{
			{"eta", "eta"}, {"target", "target"},
		} {
			if raw := strings.TrimSpace(ctx.Flag(definition.flag)); raw != "" {
				if value, err := strconv.ParseFloat(raw, 64); err == nil {
					policy[definition.field] = value
				}
			}
		}
		return policy
	}
	return cliapp.SubcommandGroup{Name: "benchmark", Description: "Read the benchmark catalog, run live playground benchmarks and screen configurations with early stopping", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("list", "List declared benchmarks, controllers and honesty gaps", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "family", Description: "filter playground, device, external or architecture"},
			{Name: "status", Description: "filter available, planned or requires_setup"},
		}}, list),
		command("playground", "Print the live benchmark playground address", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "open", Bool: true, Description: "open the playground in the default browser"},
		}}, func(ctx cliapp.RunContext) error {
			address, err := benchmarkPlaygroundAddress()
			if err != nil {
				return err
			}
			if ctx.BoolFlag("open") {
				if err := openBenchmarkPlayground(address); err != nil {
					return err
				}
			}
			_, err = fmt.Fprintln(ctx.Stdout(), address)
			return err
		}),
		command("local-vlm", "Inspect, start or stop the lifecycle-managed local CUDA VLM llama-server for the openai backend", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "action", Description: "status (default), start or stop"}},
			Flags: []cliapp.Flag{
				{Name: "port", Description: "server port (default 11555)"},
				{Name: "model-alias", Description: "model alias reported for the server (default qwen3.5:4b)"},
				{Name: "model-blob", Description: "local model/projector GGUF blob path override"},
				{Name: "lib-dir", Description: "Ollama llama-server lib directory override"},
				{Name: "min-free-mib", Description: "minimum free GPU MiB required before start (default 4600)"},
				{Name: "context-size", Description: "llama-server context window (512-32768, default 8192)"},
				{Name: "timeout-ms", Description: "health wait timeout in milliseconds (1000-300000)"},
				{Name: "force", Bool: true, Description: "replace an unhealthy recorded local-vlm process on start"},
			},
		}, func(ctx cliapp.RunContext) error {
			action := strings.ToLower(strings.TrimSpace(ctx.Positional("action")))
			if action == "" {
				action = "status"
			}
			switch action {
			case "status":
				b, err := core.Request(http.MethodGet, "/benchmarks/local-vlm", nil, nil)
				if err != nil {
					return err
				}
				return emit(ctx, b, "Local VLM server")
			case "start":
				body := map[string]any{}
				for _, declared := range []struct{ flag, field string }{
					{"port", "port"}, {"model-alias", "model_alias"}, {"model-blob", "model_blob"},
					{"lib-dir", "lib_dir"}, {"min-free-mib", "min_free_gpu_mib"}, {"context-size", "context_size"}, {"timeout-ms", "timeout_ms"},
				} {
					raw := strings.TrimSpace(ctx.Flag(declared.flag))
					if raw == "" {
						continue
					}
					if declared.field == "model_alias" || declared.field == "model_blob" || declared.field == "lib_dir" {
						body[declared.field] = raw
						continue
					}
					parsed, err := strconv.Atoi(raw)
					if err != nil {
						return fmt.Errorf("--%s must be an integer", declared.flag)
					}
					body[declared.field] = parsed
				}
				if ctx.BoolFlag("force") {
					body["force"] = true
				}
				raw, _ := json.Marshal(body)
				b, err := core.Request(http.MethodPost, "/benchmarks/local-vlm/start", nil, raw)
				if err != nil {
					return err
				}
				return emit(ctx, b, "Local VLM server")
			case "stop":
				b, err := core.Request(http.MethodPost, "/benchmarks/local-vlm/stop", nil, []byte(`{}`))
				if err != nil {
					return err
				}
				return emit(ctx, b, "Local VLM server")
			default:
				return fmt.Errorf("local-vlm action must be status, start or stop")
			}
		}),
		command("run", "Run one benchmark through a controller and show its live trial events", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "benchmark", Required: true, Description: "benchmark id from benchmark list"}},
			Flags: append([]cliapp.Flag{
				{Name: "controller", Default: "scripted-browser", Description: "controller kind"},
				{Name: "id", Description: "controller id (defaults to kind)"},
				{Name: "observation", Description: "reaction-time observation source: frame or oracle"},
				{Name: "input-mode", Description: "typing-test input mode: text or keys"},
				{Name: "graph", Description: "path to a JSON or YAML graph document; selects the graph-browser controller"},
				{Name: "policy", Description: "declared replay policy id for the simulated-policy controller"},
				{Name: "backend", Description: "model API backend: ollama or openai (OpenAI-compatible llama-server)"},
				{Name: "model", Description: "model name for a model policy"},
				{Name: "endpoint", Description: "model HTTP endpoint for a model policy"},
				{Name: "max-tokens", Description: "per-decision completion token bound for model policies"},
				{Name: "timeout-ms", Description: "per-decision model timeout in milliseconds"},
				{Name: "temperature", Description: "model temperature (0-2)"},
				{Name: "thinking", Description: "thinking-model mode: auto, true or false (default auto)"},
				{Name: "max-moves", Description: "page-enforced turn budget for turn-based fixtures or simulated-policy"},
				{Name: "max-steps", Description: "decision/step budget for simulated-policy or architecture-harness"},
				{Name: "observation-preference", Description: "architecture-harness observation channel preference: state or semantics"},
				{Name: "inference-profile", Description: "agent-session gateway policy profile: local-only, local-first, cheap-first or quality-first"},
				{Name: "staleness-policy", Description: "architecture-harness staleness policy: check or ignore"},
				{Name: "steering-policy", Description: "architecture-harness steering policy: live or cached"},
				{Name: "takeover-policy", Description: "architecture-harness human takeover policy: yield or ignore"},
				{Name: "delegation", Description: "architecture-harness delegation level: direct, semantic, skill or agent"},
				{Name: "pressure-workers", Description: "architecture-harness background CPU contention workers"},
				{Name: "tokens-per-round-trip", Description: "architecture-harness modeled token cost per parent round trip"},
				{Name: "transport", Description: "architecture-harness transport: in-process or live-session"},
				{Name: "device", Description: "device id, serial or exact name for live-session architecture trials"},
				{Name: "batch-actions", Description: "live-session architecture batch action count (1-32)"},
				{Name: "action-settle-ms", Description: "live-session architecture per-action settle time in milliseconds"},
				{Name: "inject-delay-ms", Description: "live-session architecture post-action fault injection delay in milliseconds"},
				{Name: "action-kind", Description: "session-throughput coordinate-free action: wait, key, text or semantic-target"},
				{Name: "action-target", Description: "session-throughput key name, text or semantic target"},
				{Name: "disable-fallback", Bool: true, Description: "architecture-harness option to disable observation fallback"},
				{Name: "poll-ms", Description: "oracle polling interval in milliseconds"},
				{Name: "trial-timeout-ms", Description: "per-trial timeout override in milliseconds (100-600000)"},
				contextFlag,
				{Name: "no-watch", Bool: true, Description: "start the experiment and return its id without following events"},
			}, policyFlags...),
		}, func(ctx cliapp.RunContext) error {
			options := map[string]any{}
			for _, name := range []string{"observation", "input-mode", "policy", "backend", "model", "endpoint", "thinking", "observation-preference", "inference-profile", "staleness-policy", "steering-policy", "takeover-policy", "delegation", "transport", "device", "action-kind", "action-target"} {
				if value := strings.TrimSpace(ctx.Flag(name)); value != "" {
					options[strings.ReplaceAll(name, "-", "_")] = value
				}
			}
			for _, name := range []string{"poll-ms", "max-moves", "max-steps", "max-tokens", "timeout-ms", "trial-timeout-ms", "pressure-workers", "tokens-per-round-trip", "batch-actions", "action-settle-ms", "inject-delay-ms"} {
				if value := strings.TrimSpace(ctx.Flag(name)); value != "" {
					if parsed, err := strconv.Atoi(value); err == nil {
						options[strings.ReplaceAll(name, "-", "_")] = parsed
					}
				}
			}
			if raw := strings.TrimSpace(ctx.Flag("temperature")); raw != "" {
				parsed, err := strconv.ParseFloat(raw, 64)
				if err != nil || parsed < 0 || parsed > 2 {
					return fmt.Errorf("temperature must be a number between 0 and 2")
				}
				options["temperature"] = parsed
			}
			if ctx.BoolFlag("disable-fallback") {
				options["disable_fallback"] = true
			}
			kind := strings.TrimSpace(ctx.Flag("controller"))
			if graphPath := strings.TrimSpace(ctx.Flag("graph")); graphPath != "" {
				raw, err := os.ReadFile(graphPath)
				if err != nil {
					return fmt.Errorf("read graph document: %w", err)
				}
				var graph map[string]any
				if err := yaml.Unmarshal(raw, &graph); err != nil {
					return fmt.Errorf("parse graph document: %w", err)
				}
				if len(graph) == 0 {
					return fmt.Errorf("graph document is empty")
				}
				options["graph"] = graph
				kind = "graph-browser"
			}
			id := strings.TrimSpace(ctx.Flag("id"))
			if id == "" {
				id = kind
			}
			policy := policyFromFlags(ctx)
			request := map[string]any{
				"benchmarks":  []string{ctx.Positional("benchmark")},
				"controllers": []map[string]any{{"id": id, "kind": kind, "options": options}},
				"policy":      policy,
			}
			context, err := contextFromFlags(ctx)
			if err != nil {
				return err
			}
			if len(context) > 0 {
				request["context"] = context
			}
			if seed := strings.TrimSpace(ctx.Flag("seed")); seed != "" {
				if parsed, err := strconv.ParseInt(seed, 10, 64); err == nil {
					request["seed"] = parsed
				}
			}
			if workers, err := workersFromFlags(ctx); err != nil {
				return err
			} else if workers > 0 {
				request["workers"] = workers
			}
			return create(ctx, request, "Benchmark run", "/benchmarks/experiments")
		}),
		command("adapter-check", "Probe an external benchmark adapter's setup and task inventory without spending a trial", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "benchmark", Required: true, Description: "external benchmark id from benchmark list"}},
			Flags: []cliapp.Flag{
				{Name: "command", Description: "adapter executable (overrides benchmark.adapter_command)"},
				{Name: "arg", Repeated: true, Description: "adapter argument (repeatable)"},
				{Name: "working-dir", Description: "working directory for the adapter"},
				{Name: "env", Repeated: true, Description: "adapter environment key=value (repeatable)"},
				{Name: "task-id", Description: "explicit upstream task id"},
				{Name: "task-set", Description: "upstream task-set selector"},
				{Name: "probe-timeout-ms", Description: "probe timeout in milliseconds (100-120000)"},
			},
		}, func(ctx cliapp.RunContext) error {
			body := map[string]any{}
			if command := strings.TrimSpace(ctx.Flag("command")); command != "" {
				body["command"] = command
			}
			if args := ctx.FlagValues("arg"); len(args) > 0 {
				body["args"] = args
			}
			if dir := strings.TrimSpace(ctx.Flag("working-dir")); dir != "" {
				body["working_dir"] = dir
			}
			if envValues := ctx.FlagValues("env"); len(envValues) > 0 {
				env := map[string]string{}
				for _, pair := range envValues {
					key, value, found := strings.Cut(pair, "=")
					key = strings.TrimSpace(key)
					if !found || key == "" {
						return fmt.Errorf("--env must be key=value, got %q", pair)
					}
					env[key] = value
				}
				body["env"] = env
			}
			if taskID := strings.TrimSpace(ctx.Flag("task-id")); taskID != "" {
				body["task_id"] = taskID
			}
			if taskSet := strings.TrimSpace(ctx.Flag("task-set")); taskSet != "" {
				body["task_set"] = taskSet
			}
			if raw := strings.TrimSpace(ctx.Flag("probe-timeout-ms")); raw != "" {
				parsed, err := strconv.Atoi(raw)
				if err != nil {
					return fmt.Errorf("--probe-timeout-ms must be an integer")
				}
				body["probe_timeout_ms"] = parsed
			}
			raw, _ := json.Marshal(body)
			b, err := core.Request(http.MethodPost, "/benchmarks/"+url.PathEscape(ctx.Positional("benchmark"))+"/adapter-check", nil, raw)
			if err != nil {
				return err
			}
			if err := emit(ctx, b, "Benchmark adapter check"); err != nil {
				return err
			}
			var described struct {
				Adapter string   `json:"adapter"`
				Ready   bool     `json:"ready"`
				Issues  []string `json:"issues"`
			}
			if json.Unmarshal(b, &described) == nil && !described.Ready {
				issues := strings.Join(described.Issues, "; ")
				if issues == "" {
					issues = "adapter did not report readiness"
				}
				return fmt.Errorf("adapter %q is not ready: %s", described.Adapter, issues)
			}
			return nil
		}),
		command("experiment", "Screen a benchmark × controller matrix with targets, budgets and successive-halving early stopping", cliapp.ArgSchema{Flags: append([]cliapp.Flag{
			{Name: "benchmark", Description: "benchmark id (repeatable; defaults to all available benchmarks in the catalog)"},
			{Name: "controller", Description: "controller spec: kind or id=kind,key=value,... (repeatable; defaults to scripted-browser)"},
			contextFlag,
			{Name: "no-watch", Bool: true, Description: "start the experiment and return its id without following events"},
		}, policyFlags...)}, func(ctx cliapp.RunContext) error {
			benchmarkIDs := ctx.FlagValues("benchmark")
			controllers := ctx.FlagValues("controller")
			if len(controllers) == 0 {
				controllers = []string{"scripted-browser"}
			}
			specs := make([]map[string]any, 0, len(controllers))
			for _, raw := range controllers {
				spec, err := parseBenchmarkController(raw)
				if err != nil {
					return err
				}
				specs = append(specs, spec)
			}
			request := map[string]any{
				"controllers": specs,
				"policy":      policyFromFlags(ctx),
			}
			context, err := contextFromFlags(ctx)
			if err != nil {
				return err
			}
			if len(context) > 0 {
				request["context"] = context
			}
			if len(benchmarkIDs) > 0 {
				request["benchmarks"] = benchmarkIDs
			}
			if seed := strings.TrimSpace(ctx.Flag("seed")); seed != "" {
				if parsed, err := strconv.ParseInt(seed, 10, 64); err == nil {
					request["seed"] = parsed
				}
			}
			if workers, err := workersFromFlags(ctx); err != nil {
				return err
			} else if workers > 0 {
				request["workers"] = workers
			}
			return create(ctx, request, "Benchmark experiment", "/benchmarks/experiments")
		}),
		command("optimize", "Expand a declared controller or graph-component search space into candidates and screen them with target, patience, budget and halving early stopping", cliapp.ArgSchema{Flags: append([]cliapp.Flag{
			{Name: "space", Description: "path to a JSON or YAML search space document with flat or nested-path dimensions, structural graph variants, or a full optimization request containing space; omit when using --preset"},
			{Name: "preset", Description: "declared optimization space id from the benchmark catalog; resolved through GET /api/v1/benchmarks and screens its declared benchmarks unless --benchmark overrides"},
			{Name: "benchmark", Description: "benchmark id (repeatable; defaults to the space file or preset benchmarks)"},
			contextFlag,
			{Name: "no-watch", Bool: true, Description: "start and return without following events"},
		}, policyFlags...)}, func(ctx cliapp.RunContext) error {
			spacePath := strings.TrimSpace(ctx.Flag("space"))
			presetID := strings.TrimSpace(ctx.Flag("preset"))
			if (spacePath == "") == (presetID == "") {
				return fmt.Errorf("provide exactly one of --space or --preset")
			}
			var request map[string]any
			var err error
			if presetID != "" {
				request, err = buildOptimizationPresetCLIRequest(ctx, core, presetID, policyFromFlags(ctx))
			} else {
				var raw []byte
				raw, err = os.ReadFile(spacePath)
				if err != nil {
					return fmt.Errorf("read search space: %w", err)
				}
				request, err = buildOptimizationCLIRequest(raw, ctx, policyFromFlags(ctx))
			}
			if err != nil {
				return err
			}
			context, err := contextFromFlags(ctx)
			if err != nil {
				return err
			}
			if len(context) > 0 {
				merged := map[string]any{}
				switch existing := request["context"].(type) {
				case map[string]any:
					for key, value := range existing {
						merged[key] = value
					}
				case map[string]string:
					for key, value := range existing {
						merged[key] = value
					}
				}
				for key, value := range context {
					merged[key] = value
				}
				request["context"] = merged
			}
			if workers, err := workersFromFlags(ctx); err != nil {
				return err
			} else if workers > 0 {
				request["workers"] = workers
			}
			return create(ctx, request, "Benchmark optimization", "/benchmarks/optimize")
		}),
		command("traces", "List recorded observation traces available for offline replay", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "experiment-id", Description: "filter traces by experiment id"},
			{Name: "limit", Description: "maximum number of traces (default 20, max 100)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if experiment := strings.TrimSpace(ctx.Flag("experiment-id")); experiment != "" {
				query.Set("experiment_id", experiment)
			}
			if limit := strings.TrimSpace(ctx.Flag("limit")); limit != "" {
				query.Set("limit", limit)
			}
			path := "/benchmarks/traces"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark observation traces")
		}),
		command("trace", "Read one bounded observation trace with frames and oracle labels", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "trace id from benchmark traces"}},
		}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/benchmarks/traces/"+url.PathEscape(ctx.Positional("id")), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark observation trace")
		}),
		command("replay", "Score declared detectors, state policies, Ollama state/vision models or agent graphs offline against one recorded observation trace", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "trace-id", Required: true, Description: "trace id from benchmark traces"}},
			Flags: []cliapp.Flag{
				{Name: "detector", Repeated: true, Description: "frame replay detector id (repeatable; defaults to all detectors for the trace fixture)"},
				{Name: "policy", Repeated: true, Description: "turn-based replay policy id (repeatable; defaults to all policies for the trace fixture)"},
				{Name: "graph", Repeated: true, Description: "path to a JSON or YAML graph document to replay over recorded states (repeatable)"},
				{Name: "backend", Description: "model API backend: ollama or openai (OpenAI-compatible llama-server)"},
				{Name: "model", Description: "model name; enables an offline model replay policy, or supplies the model option when --graph is used"},
				{Name: "model-id", Description: "replay result label for the model policy (default ollama)"},
				{Name: "endpoint", Description: "model HTTP endpoint for model replay (default depends on backend)"},
				{Name: "prompt-style", Description: "model replay prompt variant: direct or guided"},
				{Name: "history", Description: "recorded action history entries included in each model prompt (0-8)"},
				{Name: "temperature", Description: "model replay temperature (0-2)"},
				{Name: "max-tokens", Description: "per-decision completion token bound"},
				{Name: "timeout-ms", Description: "per-decision model timeout in milliseconds"},
				{Name: "seed", Description: "optional deterministic model seed"},
			},
		}, func(ctx cliapp.RunContext) error {
			request := map[string]any{}
			if detectors := ctx.FlagValues("detector"); len(detectors) > 0 {
				request["detectors"] = detectors
			}
			if policies := ctx.FlagValues("policy"); len(policies) > 0 {
				request["policies"] = policies
			}
			modelOptions := map[string]any{}
			if modelName := strings.TrimSpace(ctx.Flag("model")); modelName != "" {
				modelOptions["model"] = modelName
			}
			for _, declared := range []struct{ flag, field string }{
				{"backend", "backend"}, {"endpoint", "endpoint"}, {"prompt-style", "prompt_style"},
			} {
				if value := strings.TrimSpace(ctx.Flag(declared.flag)); value != "" {
					modelOptions[declared.field] = value
				}
			}
			for _, declared := range []struct{ flag, field string }{
				{"history", "history"}, {"max-tokens", "max_tokens"},
				{"timeout-ms", "timeout_ms"}, {"seed", "seed"},
			} {
				if raw := strings.TrimSpace(ctx.Flag(declared.flag)); raw != "" {
					parsed, err := strconv.Atoi(raw)
					if err != nil {
						return fmt.Errorf("%s must be an integer", declared.flag)
					}
					modelOptions[declared.field] = parsed
				}
			}
			if raw := strings.TrimSpace(ctx.Flag("temperature")); raw != "" {
				parsed, err := strconv.ParseFloat(raw, 64)
				if err != nil {
					return fmt.Errorf("temperature must be a number")
				}
				modelOptions["temperature"] = parsed
			}
			graphPaths := ctx.FlagValues("graph")
			if len(graphPaths) > 0 {
				graphs := make([]map[string]any, 0, len(graphPaths))
				seen := map[string]int{}
				for _, graphPath := range graphPaths {
					raw, err := os.ReadFile(strings.TrimSpace(graphPath))
					if err != nil {
						return fmt.Errorf("read replay graph: %w", err)
					}
					var document map[string]any
					if err := yaml.Unmarshal(raw, &document); err != nil {
						return fmt.Errorf("parse replay graph: %w", err)
					}
					if len(document) == 0 {
						return fmt.Errorf("replay graph document %q is empty", graphPath)
					}
					id := strings.TrimSuffix(filepath.Base(graphPath), filepath.Ext(graphPath))
					if id == "" || id == "." {
						id = "graph"
					}
					seen[id]++
					if seen[id] > 1 {
						id = fmt.Sprintf("%s-%d", id, seen[id])
					}
					graph := map[string]any{"id": id, "spec": document}
					if len(modelOptions) > 0 {
						options := map[string]any{}
						for key, value := range modelOptions {
							options[key] = value
						}
						graph["options"] = options
					}
					graphs = append(graphs, graph)
				}
				request["graphs"] = graphs
			} else if _, hasModel := modelOptions["model"]; hasModel {
				modelID := strings.TrimSpace(ctx.Flag("model-id"))
				if modelID == "" {
					modelID = "ollama"
				}
				request["model"] = map[string]any{"id": modelID, "options": modelOptions}
			}
			body, _ := json.Marshal(request)
			b, err := core.Request(http.MethodPost, "/benchmarks/traces/"+url.PathEscape(ctx.Positional("trace-id"))+"/replay", nil, body)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark trace replay")
		}),
		command("simulate", "Run closed-loop deterministic fixture simulations offline for declared policies, an action script or a recorded state trace", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "fixture", Description: "fixture to simulate (2048, minesweeper, snake, chrome-dino, flappy-bird, pong, tetris, rhythm)"},
			{Name: "policy", Repeated: true, Description: "declared replay policy id (repeatable; defaults to all policies for the fixture)"},
			{Name: "seeds", Description: "comma-separated integer seeds (e.g. 1,2,3; cannot be combined with --seed/--trials)"},
			{Name: "seed", Description: "base seed (with --trials) or the single seed for actions/trace simulation"},
			{Name: "trials", Description: "number of consecutive seeds starting at --seed (default 1)"},
			{Name: "max-steps", Description: "decision/step budget per trial (default simulator limit)"},
			{Name: "max-moves", Description: "fixture turn budget for 2048 or minesweeper"},
			{Name: "trace", Description: "state trace id whose recorded actions are replayed through the seeded fixture model"},
			{Name: "actions", Description: "JSON action array (or @file) to step through the fixture model"},
		}}, func(ctx cliapp.RunContext) error {
			request := map[string]any{}
			if fixture := strings.TrimSpace(ctx.Flag("fixture")); fixture != "" {
				request["fixture"] = fixture
			}
			if policies := ctx.FlagValues("policy"); len(policies) > 0 {
				request["policies"] = policies
			}
			if raw := strings.TrimSpace(ctx.Flag("seeds")); raw != "" {
				seeds := make([]int64, 0)
				for _, part := range strings.Split(raw, ",") {
					part = strings.TrimSpace(part)
					if part == "" {
						continue
					}
					parsed, err := strconv.ParseInt(part, 10, 64)
					if err != nil {
						return fmt.Errorf("seeds must be comma-separated integers: %q", raw)
					}
					seeds = append(seeds, parsed)
				}
				if len(seeds) == 0 {
					return fmt.Errorf("seeds is empty")
				}
				request["seeds"] = seeds
			}
			if raw := strings.TrimSpace(ctx.Flag("seed")); raw != "" {
				parsed, err := strconv.ParseInt(raw, 10, 64)
				if err != nil {
					return fmt.Errorf("seed must be an integer")
				}
				request["seed"] = parsed
			}
			for _, declared := range []struct{ flag, field string }{
				{"trials", "trials"}, {"max-steps", "max_steps"}, {"max-moves", "max_moves"},
			} {
				if raw := strings.TrimSpace(ctx.Flag(declared.flag)); raw != "" {
					parsed, err := strconv.Atoi(raw)
					if err != nil {
						return fmt.Errorf("%s must be an integer", declared.flag)
					}
					request[declared.field] = parsed
				}
			}
			if traceID := strings.TrimSpace(ctx.Flag("trace")); traceID != "" {
				request["trace_id"] = traceID
			}
			if rawActions := strings.TrimSpace(ctx.Flag("actions")); rawActions != "" {
				if strings.HasPrefix(rawActions, "@") {
					path := strings.TrimSpace(strings.TrimPrefix(rawActions, "@"))
					data, err := os.ReadFile(path)
					if err != nil {
						return fmt.Errorf("read actions file: %w", err)
					}
					rawActions = strings.TrimSpace(string(data))
				}
				var actions []map[string]any
				if err := json.Unmarshal([]byte(rawActions), &actions); err != nil {
					return fmt.Errorf("actions must be a JSON array of action objects: %w", err)
				}
				if len(actions) == 0 {
					return fmt.Errorf("actions is empty")
				}
				request["actions"] = actions
			}
			body, _ := json.Marshal(request)
			b, err := core.Request(http.MethodPost, "/benchmarks/simulations", nil, body)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark simulation")
		}),
		command("simulations", "List persisted closed-loop deterministic fixture simulations", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "fixture", Description: "filter simulations by fixture"},
			{Name: "limit", Description: "maximum number of simulations (default 20, max 100)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if fixture := strings.TrimSpace(ctx.Flag("fixture")); fixture != "" {
				query.Set("fixture", fixture)
			}
			if limit := strings.TrimSpace(ctx.Flag("limit")); limit != "" {
				query.Set("limit", limit)
			}
			path := "/benchmarks/simulations"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark simulations")
		}),
		command("simulation", "Read one persisted closed-loop deterministic fixture simulation", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "simulation id from benchmark simulations"}},
		}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/benchmarks/simulations/"+url.PathEscape(ctx.Positional("id")), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark simulation")
		}),
		command("route", "Choose the best measured configuration under hard constraints and report the gap to the best measured configuration", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "benchmark", Required: true, Description: "benchmark id from benchmark list"}},
			Flags: []cliapp.Flag{
				{Name: "max-wall-ms", Description: "maximum average wall time per measured trial in milliseconds"},
				{Name: "max-cost-micros", Description: "maximum average cost per measured trial in micros"},
				{Name: "max-inference-calls", Description: "maximum average inference calls per measured trial"},
				{Name: "min-success-rate", Description: "minimum measured passed-trial ratio (0-1)"},
				{Name: "require-target", Bool: true, Description: "require the configuration's median to meet the benchmark target"},
				{Name: "allowed-kinds", Description: "comma-separated controller kinds to allow"},
				{Name: "excluded-kinds", Description: "comma-separated controller kinds to exclude"},
				{Name: "context", Repeated: true, Description: "scope evidence to experiments with this context key=value (repeatable; all pairs must match)"},
			},
		}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			for flag, field := range map[string]string{
				"max-wall-ms": "max_wall_ms", "max-cost-micros": "max_cost_micros",
				"max-inference-calls": "max_inference_calls", "min-success-rate": "min_success_rate",
				"allowed-kinds": "allowed_kinds", "excluded-kinds": "excluded_kinds",
			} {
				if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
					query.Set(field, value)
				}
			}
			if contextValues := ctx.FlagValues("context"); len(contextValues) > 0 {
				for _, value := range contextValues {
					if trimmed := strings.TrimSpace(value); trimmed != "" {
						query.Add("context", trimmed)
					}
				}
			}
			if ctx.BoolFlag("require-target") {
				query.Set("require_target", "true")
			}
			path := "/benchmarks/" + url.PathEscape(ctx.Positional("benchmark")) + "/route"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route")
		}),
		command("route-policy", "Apply a deployable router policy to choose a configuration for one benchmark and target task context from training evidence", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "benchmark", Required: true, Description: "benchmark id from benchmark list"}},
			Flags: []cliapp.Flag{
				{Name: "request", Description: "path to a JSON or YAML RoutePolicyRequest document (needed for policy rules or custom policy requests)"},
				{Name: "policy", Description: "deployable policy kind: global, context-exact, context-nearest, context-tree, context-linucb or rules (default global; use --request for policy options)"},
				{Name: "task-set", Description: "scope training evidence to this catalog task set's train selector, excluding its holdout"},
				{Name: "context", Repeated: true, Description: "target task context feature key=value (repeatable)"},
				{Name: "strip-context-key", Repeated: true, Description: "scope-only context key removed from task features (repeatable; e.g. split)"},
				{Name: "max-wall-ms", Description: "maximum average wall time per measured trial in milliseconds"},
				{Name: "max-cost-micros", Description: "maximum average cost per measured trial in micros"},
				{Name: "max-inference-calls", Description: "maximum average inference calls per measured trial"},
				{Name: "min-success-rate", Description: "minimum measured passed-trial ratio (0-1)"},
				{Name: "require-target", Bool: true, Description: "require configurations to meet the benchmark target"},
				{Name: "allowed-kinds", Description: "comma-separated controller kinds to allow"},
				{Name: "excluded-kinds", Description: "comma-separated controller kinds to exclude"},
			},
		}, func(ctx cliapp.RunContext) error {
			var document []byte
			if path := strings.TrimSpace(ctx.Flag("request")); path != "" {
				raw, err := os.ReadFile(path)
				if err != nil {
					return fmt.Errorf("read route policy request: %w", err)
				}
				if strings.TrimSpace(string(raw)) == "" {
					return fmt.Errorf("route policy request document is empty")
				}
				document = raw
			}
			request, err := buildRoutePolicyCLIRequest(ctx, document)
			if err != nil {
				return err
			}
			body, _ := json.Marshal(request)
			b, err := core.Request(http.MethodPost, "/benchmarks/"+url.PathEscape(ctx.Positional("benchmark"))+"/route-policy", nil, body)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route policy")
		}),
		command("route-run", "Run the benchmark configuration selected by a persisted route decision and capture its feedback automatically", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "decision", Required: true, Description: "decision_id from route-policy"}},
			Flags: append([]cliapp.Flag{
				{Name: "route-note", Description: "bounded note stored with the captured feedback"},
				{Name: "no-watch", Bool: true, Description: "start the experiment and return its id without following events"},
			}, policyFlags...),
		}, func(ctx cliapp.RunContext) error {
			request := map[string]any{
				"route_decision_id": ctx.Positional("decision"),
				"policy":            policyFromFlags(ctx),
			}
			if note := strings.TrimSpace(ctx.Flag("route-note")); note != "" {
				request["route_note"] = note
			}
			if seed := strings.TrimSpace(ctx.Flag("seed")); seed != "" {
				parsed, err := strconv.ParseInt(seed, 10, 64)
				if err != nil {
					return fmt.Errorf("seed must be an integer")
				}
				request["seed"] = parsed
			}
			if workers, err := workersFromFlags(ctx); err != nil {
				return err
			} else if workers > 0 {
				request["workers"] = workers
			}
			return create(ctx, request, "Benchmark route run", "/benchmarks/experiments")
		}),
		command("evaluate-router", "Evaluate declared router policies against held-out task-set evidence and report gaps to best known", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "request", Description: "path to a JSON or YAML RouteEvaluationRequest document (needed for policy rules or custom task-set requests)"},
			{Name: "task-set", Description: "task set id from benchmark list (alternative to inline --holdout)"},
			{Name: "holdout", Repeated: true, Description: "inline held-out context selector key=value (repeatable; all pairs must match)"},
			{Name: "train", Repeated: true, Description: "inline training context selector key=value (repeatable; held-out always wins)"},
			{Name: "strip-context-key", Repeated: true, Description: "scope-only context key removed from task features (repeatable; e.g. split)"},
			{Name: "benchmark", Repeated: true, Description: "benchmark id filter (repeatable; must exist in the task set when it declares benchmarks)"},
			{Name: "policy", Repeated: true, Description: "policy kind to evaluate (repeatable: global, context-exact, context-nearest, context-tree, context-linucb, rules, oracle; defaults to deployable policies plus oracle; use --request for rules or learned-policy options)"},
			{Name: "max-wall-ms", Description: "maximum average wall time per measured trial in milliseconds"},
			{Name: "max-cost-micros", Description: "maximum average cost per measured trial in micros"},
			{Name: "max-inference-calls", Description: "maximum average inference calls per measured trial"},
			{Name: "min-success-rate", Description: "minimum measured passed-trial ratio (0-1)"},
			{Name: "require-target", Bool: true, Description: "require configurations to meet the benchmark target"},
			{Name: "allowed-kinds", Description: "comma-separated controller kinds to allow"},
			{Name: "excluded-kinds", Description: "comma-separated controller kinds to exclude"},
		}}, func(ctx cliapp.RunContext) error {
			var document []byte
			if path := strings.TrimSpace(ctx.Flag("request")); path != "" {
				raw, err := os.ReadFile(path)
				if err != nil {
					return fmt.Errorf("read route evaluation request: %w", err)
				}
				if strings.TrimSpace(string(raw)) == "" {
					return fmt.Errorf("route evaluation request document is empty")
				}
				document = raw
			}
			request, err := buildRouteEvaluationCLIRequest(ctx, document)
			if err != nil {
				return err
			}
			body, _ := json.Marshal(request)
			b, err := core.Request(http.MethodPost, "/benchmarks/route-evaluations", nil, body)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route evaluation")
		}),
		command("router-evaluations", "List persisted held-out router-gap evaluations", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "task-set", Description: "filter by task set id"},
			{Name: "limit", Description: "maximum number of evaluations (default 20)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if taskSet := strings.TrimSpace(ctx.Flag("task-set")); taskSet != "" {
				query.Set("task_set_id", taskSet)
			}
			if limit := strings.TrimSpace(ctx.Flag("limit")); limit != "" {
				query.Set("limit", limit)
			}
			path := "/benchmarks/route-evaluations"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route evaluations")
		}),
		command("router-evaluation", "Read one persisted held-out router-gap evaluation", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "route evaluation id from benchmark router-evaluations"}},
		}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/benchmarks/route-evaluations/"+url.PathEscape(ctx.Positional("id")), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route evaluation")
		}),
		command("route-decision", "Read one persisted runtime route-policy decision", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "route decision id from route-policy"}},
		}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/benchmarks/route-decisions/"+url.PathEscape(ctx.Positional("id")), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route decision")
		}),
		command("route-decisions", "List persisted runtime route-policy decisions newest first", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "benchmark", Description: "filter by benchmark id"},
			{Name: "policy", Description: "filter by route policy id"},
			{Name: "limit", Description: "maximum number of decisions (default 20)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if benchmark := strings.TrimSpace(ctx.Flag("benchmark")); benchmark != "" {
				query.Set("benchmark_id", benchmark)
			}
			if policy := strings.TrimSpace(ctx.Flag("policy")); policy != "" {
				query.Set("policy_id", policy)
			}
			if limit := strings.TrimSpace(ctx.Flag("limit")); limit != "" {
				query.Set("limit", limit)
			}
			path := "/benchmarks/route-decisions"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route decisions")
		}),
		command("route-feedback", "Report a live outcome for a persisted route decision and update adaptive router state", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "request", Description: "path to a JSON or YAML RouteFeedbackRequest document"},
			{Name: "decision", Description: "decision_id from route-policy"},
			{Name: "metric", Description: "observed benchmark primary metric (required for successful feedback)"},
			{Name: "failed", Bool: true, Description: "record the outcome as a failure (reward 0, regret 1)"},
			{Name: "wall-ms", Description: "observed wall time in milliseconds"},
			{Name: "actions", Description: "observed action count"},
			{Name: "cost-micros", Description: "observed inference cost in micros"},
			{Name: "inference-calls", Description: "observed inference call count"},
			{Name: "input-tokens", Description: "observed input token count"},
			{Name: "output-tokens", Description: "observed output token count"},
			{Name: "note", Description: "bounded free-form note about the outcome"},
		}}, func(ctx cliapp.RunContext) error {
			var document []byte
			if path := strings.TrimSpace(ctx.Flag("request")); path != "" {
				raw, err := os.ReadFile(path)
				if err != nil {
					return fmt.Errorf("read route feedback request: %w", err)
				}
				if strings.TrimSpace(string(raw)) == "" {
					return fmt.Errorf("route feedback request document is empty")
				}
				document = raw
			}
			request, err := buildRouteFeedbackCLIRequest(ctx, document)
			if err != nil {
				return err
			}
			body, _ := json.Marshal(request)
			b, err := core.Request(http.MethodPost, "/benchmarks/route-feedback", nil, body)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route feedback")
		}),
		command("router-feedbacks", "List persisted live routing outcomes newest first", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "benchmark", Description: "filter by benchmark id"},
			{Name: "policy", Description: "filter by route policy id"},
			{Name: "task-set", Description: "filter by task set id"},
			{Name: "limit", Description: "maximum number of outcomes (default 20)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if benchmark := strings.TrimSpace(ctx.Flag("benchmark")); benchmark != "" {
				query.Set("benchmark_id", benchmark)
			}
			if policy := strings.TrimSpace(ctx.Flag("policy")); policy != "" {
				query.Set("policy_id", policy)
			}
			if taskSet := strings.TrimSpace(ctx.Flag("task-set")); taskSet != "" {
				query.Set("task_set_id", taskSet)
			}
			if limit := strings.TrimSpace(ctx.Flag("limit")); limit != "" {
				query.Set("limit", limit)
			}
			path := "/benchmarks/route-feedback"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route feedback")
		}),
		command("router-feedback", "Read one persisted live routing outcome", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "route feedback id from router-feedbacks"}},
		}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/benchmarks/route-feedback/"+url.PathEscape(ctx.Positional("id")), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark route feedback")
		}),
		command("router-state", "Summarize adaptive router state, cumulative regret and recent regret drift", cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "benchmark", Description: "filter by benchmark id"},
			{Name: "policy", Description: "filter by route policy id"},
			{Name: "task-set", Description: "filter by task set id"},
			{Name: "drift-window", Description: "observations per comparison window (1-50; default 5)"},
		}}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if benchmark := strings.TrimSpace(ctx.Flag("benchmark")); benchmark != "" {
				query.Set("benchmark_id", benchmark)
			}
			if policy := strings.TrimSpace(ctx.Flag("policy")); policy != "" {
				query.Set("policy_id", policy)
			}
			if taskSet := strings.TrimSpace(ctx.Flag("task-set")); taskSet != "" {
				query.Set("task_set_id", taskSet)
			}
			if window := strings.TrimSpace(ctx.Flag("drift-window")); window != "" {
				query.Set("drift_window", window)
			}
			path := "/benchmarks/router-state"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark router state")
		}),
		command("get", "Read one benchmark experiment and its per-arm measurements", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "experiment id"}},
		}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/benchmarks/experiments/"+ctx.Positional("id"), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark experiment")
		}),
		command("compare", "Compare a benchmark experiment with a baseline or previous matching run and report regressions", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "candidate experiment id"}},
			Flags: []cliapp.Flag{
				{Name: "baseline", Description: "baseline experiment id (defaults to the most recent older matching run)"},
				{Name: "tolerance-percent", Default: "5", Description: "relative change within which a metric is unchanged (0-100)"},
			},
		}, func(ctx cliapp.RunContext) error {
			query := url.Values{}
			if baseline := strings.TrimSpace(ctx.Flag("baseline")); baseline != "" {
				query.Set("baseline", baseline)
			}
			if raw := strings.TrimSpace(ctx.Flag("tolerance-percent")); raw != "" {
				parsed, err := strconv.ParseFloat(raw, 64)
				if err != nil || parsed < 0 || parsed > 100 {
					return fmt.Errorf("tolerance-percent must be a number between 0 and 100")
				}
				query.Set("tolerance_percent", strconv.FormatFloat(parsed, 'f', -1, 64))
			}
			path := "/benchmarks/experiments/" + url.PathEscape(ctx.Positional("id")) + "/compare"
			if encoded := query.Encode(); encoded != "" {
				path += "?" + encoded
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark comparison")
		}),
		command("export", "Export a checksummed portable record of a benchmark experiment", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "experiment id"}},
			Flags: []cliapp.Flag{
				{Name: "out", Description: "write the JSON export to this path instead of stdout"},
				{Name: "include-traces", Bool: true, Description: "include bounded full observation traces (up to 50 traces / 8 MiB)"},
			},
		}, func(ctx cliapp.RunContext) error {
			path := "/benchmarks/experiments/" + url.PathEscape(ctx.Positional("id")) + "/export"
			if ctx.BoolFlag("include-traces") {
				path += "?include_traces=1"
			}
			b, err := core.Request(http.MethodGet, path, nil, nil)
			if err != nil {
				return err
			}
			if out := strings.TrimSpace(ctx.Flag("out")); out != "" {
				if err := os.WriteFile(out, b, 0o600); err != nil {
					return fmt.Errorf("write experiment export: %w", err)
				}
				_, err = fmt.Fprintln(ctx.Stdout(), out)
				return err
			}
			return emit(ctx, b, "Benchmark experiment export")
		}),
		command("import", "Import a checksummed portable benchmark experiment record", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "file", Required: true, Description: "path to an exported JSON experiment record"}},
		}, func(ctx cliapp.RunContext) error {
			raw, err := os.ReadFile(ctx.Positional("file"))
			if err != nil {
				return fmt.Errorf("read experiment export: %w", err)
			}
			b, err := core.Request(http.MethodPost, "/benchmarks/experiments/import", nil, raw)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Benchmark experiment import")
		}),
		command("watch", "Follow a benchmark experiment's live or recorded events", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "experiment id"}},
			Flags:       []cliapp.Flag{{Name: "after", Description: "replay events after this sequence id"}},
		}, func(ctx cliapp.RunContext) error {
			path := "/benchmarks/experiments/" + url.PathEscape(ctx.Positional("id")) + "/events"
			if raw := strings.TrimSpace(ctx.Flag("after")); raw != "" {
				parsed, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || parsed < 0 {
					return fmt.Errorf("after must be a non-negative integer sequence id")
				}
				path += "?after=" + strconv.FormatInt(parsed, 10)
			}
			return streamDeviceEvents(ctx, core, path)
		}),
		command("cancel", "Cancel a running benchmark experiment", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "experiment id"}},
		}, func(ctx cliapp.RunContext) error {
			return post(ctx, core, "/benchmarks/experiments/"+ctx.Positional("id")+"/cancel", map[string]any{}, "Benchmark experiment")
		}),
	}}
}

func buildOptimizationCLIRequest(raw []byte, ctx cliapp.RunContext, policy map[string]any) (map[string]any, error) {
	var document map[string]any
	if err := yaml.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("parse search space: %w", err)
	}
	if len(document) == 0 {
		return nil, fmt.Errorf("search space document is empty")
	}
	space := document
	request := map[string]any{}
	if nested, ok := document["space"].(map[string]any); ok {
		space = nested
		for key, value := range document {
			if key != "space" {
				request[key] = value
			}
		}
	}
	request["space"] = space
	applyOptimizationCLIFlags(ctx, request, policy)
	return request, nil
}

func buildOptimizationPresetCLIRequest(ctx cliapp.RunContext, core *cliapp.ScenarioApp, presetID string, policy map[string]any) (map[string]any, error) {
	body, err := core.Request(http.MethodGet, "/benchmarks", nil, nil)
	if err != nil {
		return nil, err
	}
	var catalog struct {
		OptimizationSpaces []struct {
			ID         string         `json:"id"`
			Benchmarks []string       `json:"benchmarks"`
			Space      map[string]any `json:"space"`
		} `json:"optimization_spaces"`
	}
	if err := json.Unmarshal(body, &catalog); err != nil {
		return nil, fmt.Errorf("read optimization spaces from benchmark catalog: %w", err)
	}
	for _, preset := range catalog.OptimizationSpaces {
		if preset.ID != presetID {
			continue
		}
		request := map[string]any{
			"benchmarks": append([]string(nil), preset.Benchmarks...),
			"space":      preset.Space,
		}
		applyOptimizationCLIFlags(ctx, request, policy)
		return request, nil
	}
	return nil, fmt.Errorf("optimization space %q is not declared by the benchmark catalog", presetID)
}

func applyOptimizationCLIFlags(ctx cliapp.RunContext, request, policy map[string]any) {
	if benchmarkIDs := ctx.FlagValues("benchmark"); len(benchmarkIDs) > 0 {
		request["benchmarks"] = benchmarkIDs
	}
	if len(policy) > 0 {
		existing, _ := request["policy"].(map[string]any)
		merged := map[string]any{}
		for key, value := range existing {
			merged[key] = value
		}
		for key, value := range policy {
			merged[key] = value
		}
		request["policy"] = merged
	}
	if seed := strings.TrimSpace(ctx.Flag("seed")); seed != "" {
		if parsed, err := strconv.ParseInt(seed, 10, 64); err == nil {
			request["seed"] = parsed
		}
	}
}

func contextFromFlags(ctx cliapp.RunContext) (map[string]string, error) {
	return parseContextFlagValues(ctx.FlagValues("context"))
}

func parseContextFlagValues(values []string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := map[string]string{}
	for _, raw := range values {
		pair := strings.TrimSpace(raw)
		if pair == "" {
			continue
		}
		key, value, found := strings.Cut(pair, "=")
		if !found {
			return nil, fmt.Errorf("context %q must be key=value", pair)
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if key == "" || value == "" {
			return nil, fmt.Errorf("context %q requires a key and value", pair)
		}
		if _, exists := out[key]; exists {
			return nil, fmt.Errorf("context key %q is repeated", key)
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func buildRouteFeedbackCLIRequest(ctx cliapp.RunContext, document []byte) (map[string]any, error) {
	request := map[string]any{}
	if len(document) > 0 {
		if err := yaml.Unmarshal(document, &request); err != nil {
			return nil, fmt.Errorf("parse route feedback request: %w", err)
		}
		if len(request) == 0 {
			return nil, fmt.Errorf("route feedback request document is empty")
		}
	}
	if decision := strings.TrimSpace(ctx.Flag("decision")); decision != "" {
		request["decision_id"] = decision
	}
	if raw := strings.TrimSpace(ctx.Flag("metric")); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("metric must be a number")
		}
		request["metric"] = parsed
	}
	if ctx.BoolFlag("failed") {
		request["success"] = false
	}
	for flag, field := range map[string]string{
		"wall-ms": "wall_ms", "actions": "actions", "cost-micros": "cost_micros",
		"inference-calls": "inference_calls", "input-tokens": "input_tokens",
		"output-tokens": "output_tokens",
	} {
		if raw := strings.TrimSpace(ctx.Flag(flag)); raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%s must be an integer", flag)
			}
			if field == "wall_ms" || field == "cost_micros" {
				request[field] = parsed
			} else {
				request[field] = int(parsed)
			}
		}
	}
	if note := strings.TrimSpace(ctx.Flag("note")); note != "" {
		request["note"] = note
	}
	return request, nil
}

func buildRouteEvaluationCLIRequest(ctx cliapp.RunContext, document []byte) (map[string]any, error) {
	request := map[string]any{}
	if len(document) > 0 {
		if err := yaml.Unmarshal(document, &request); err != nil {
			return nil, fmt.Errorf("parse route evaluation request: %w", err)
		}
		if len(request) == 0 {
			return nil, fmt.Errorf("route evaluation request document is empty")
		}
	}
	if taskSet := strings.TrimSpace(ctx.Flag("task-set")); taskSet != "" {
		request["task_set_id"] = taskSet
	}
	if holdout, err := parseContextFlagValues(ctx.FlagValues("holdout")); err != nil {
		return nil, fmt.Errorf("holdout: %w", err)
	} else if len(holdout) > 0 {
		request["holdout"] = holdout
	}
	if train, err := parseContextFlagValues(ctx.FlagValues("train")); err != nil {
		return nil, fmt.Errorf("train: %w", err)
	} else if len(train) > 0 {
		request["train"] = train
	}
	if stripValues := ctx.FlagValues("strip-context-key"); len(stripValues) > 0 {
		keys := make([]string, 0, len(stripValues))
		for _, raw := range stripValues {
			key := strings.TrimSpace(raw)
			if key == "" {
				return nil, fmt.Errorf("strip-context-key must not be empty")
			}
			keys = append(keys, key)
		}
		request["strip_context_keys"] = keys
	}
	if benchmarks := ctx.FlagValues("benchmark"); len(benchmarks) > 0 {
		request["benchmarks"] = benchmarks
	}
	if policies := ctx.FlagValues("policy"); len(policies) > 0 {
		specs := make([]map[string]any, 0, len(policies))
		for _, raw := range policies {
			kind := strings.TrimSpace(raw)
			if kind == "" {
				continue
			}
			specs = append(specs, map[string]any{"kind": kind})
		}
		if len(specs) > 0 {
			request["policies"] = specs
		}
	}
	if err := applyRouteConstraintFlags(ctx, request); err != nil {
		return nil, err
	}
	return request, nil
}

func applyRouteConstraintFlags(ctx cliapp.RunContext, request map[string]any) error {
	constraints, ok := request["constraints"].(map[string]any)
	if !ok {
		constraints = map[string]any{}
	}
	anyConstraint := len(constraints) > 0
	for flag, field := range map[string]string{
		"max-wall-ms": "max_wall_ms", "max-cost-micros": "max_cost_micros",
		"max-inference-calls": "max_inference_calls", "min-success-rate": "min_success_rate",
		"allowed-kinds": "allowed_kinds", "excluded-kinds": "excluded_kinds",
	} {
		if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
			if field == "allowed_kinds" || field == "excluded_kinds" {
				parts := []string{}
				for _, part := range strings.Split(value, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" {
						parts = append(parts, trimmed)
					}
				}
				constraints[field] = parts
			} else {
				parsed, err := strconv.ParseFloat(value, 64)
				if err != nil {
					return fmt.Errorf("%s must be a number", flag)
				}
				constraints[field] = parsed
			}
			anyConstraint = true
		}
	}
	if ctx.BoolFlag("require-target") {
		constraints["require_target"] = true
		anyConstraint = true
	}
	if anyConstraint {
		request["constraints"] = constraints
	}
	return nil
}

func buildRoutePolicyCLIRequest(ctx cliapp.RunContext, document []byte) (map[string]any, error) {
	request := map[string]any{}
	if len(document) > 0 {
		if err := yaml.Unmarshal(document, &request); err != nil {
			return nil, fmt.Errorf("parse route policy request: %w", err)
		}
		if len(request) == 0 {
			return nil, fmt.Errorf("route policy request document is empty")
		}
	}
	if policy := strings.TrimSpace(ctx.Flag("policy")); policy != "" {
		request["policy"] = map[string]any{"kind": policy}
	}
	if _, ok := request["policy"]; !ok {
		request["policy"] = map[string]any{"kind": "global"}
	}
	if taskSet := strings.TrimSpace(ctx.Flag("task-set")); taskSet != "" {
		request["task_set_id"] = taskSet
	}
	if context, err := parseContextFlagValues(ctx.FlagValues("context")); err != nil {
		return nil, fmt.Errorf("context: %w", err)
	} else if len(context) > 0 {
		request["context"] = context
	}
	if stripValues := ctx.FlagValues("strip-context-key"); len(stripValues) > 0 {
		keys := make([]string, 0, len(stripValues))
		for _, raw := range stripValues {
			key := strings.TrimSpace(raw)
			if key == "" {
				return nil, fmt.Errorf("strip-context-key must not be empty")
			}
			keys = append(keys, key)
		}
		request["strip_context_keys"] = keys
	}
	if err := applyRouteConstraintFlags(ctx, request); err != nil {
		return nil, err
	}
	return request, nil
}

func parseBenchmarkController(raw string) (map[string]any, error) {
	parts := strings.Split(raw, ",")
	head := strings.TrimSpace(parts[0])
	if head == "" {
		return nil, fmt.Errorf("controller spec is empty")
	}
	id, kind := head, head
	if left, right, found := strings.Cut(head, "="); found {
		id, kind = strings.TrimSpace(left), strings.TrimSpace(right)
	}
	if id == "" || kind == "" {
		return nil, fmt.Errorf("controller spec %q requires id=kind", raw)
	}
	options := map[string]any{}
	for _, option := range parts[1:] {
		key, value, found := strings.Cut(strings.TrimSpace(option), "=")
		if !found || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("controller option %q must be key=value", option)
		}
		var parsed any = value
		// Parse numbers first: strconv.ParseBool also accepts "1" and "0", which
		// would silently turn a numeric option such as history=1 into a boolean.
		if intValue, err := strconv.Atoi(value); err == nil {
			parsed = intValue
		} else if floatValue, err := strconv.ParseFloat(value, 64); err == nil {
			parsed = floatValue
		} else if boolValue, err := strconv.ParseBool(value); err == nil {
			parsed = boolValue
		}
		key = strings.TrimSpace(key)
		if key == "args" {
			// Repeat the option to pass multiple arguments without inventing a
			// second argument syntax: args=--suite,args=demo.
			switch existing := options[key].(type) {
			case []string:
				options[key] = append(existing, fmt.Sprint(parsed))
			case string:
				options[key] = []string{existing, fmt.Sprint(parsed)}
			default:
				options[key] = []string{fmt.Sprint(parsed)}
			}
			continue
		}
		options[key] = parsed
	}
	spec := map[string]any{"id": id, "kind": kind}
	if len(options) > 0 {
		spec["options"] = options
	}
	return spec, nil
}

// benchmarkPlaygroundAddress resolves the real loopback HTTP API address.
// The owner-socket transport uses a synthetic host name that a browser
// cannot resolve, so printing APIClient.BaseURL would hand back a dead URL.
func benchmarkPlaygroundAddress() (string, error) {
	target := cliutil.ResolveShadowTarget("device-control")
	port := cliutil.LookupScenarioPort(context.Background(), target, "API_PORT", cliutil.PortCachePolicy{})
	if !port.Resolved() {
		return "", fmt.Errorf("Device Control is not running; start it with `vrooli scenario start device-control`: %v", port.Err)
	}
	return "http://" + net.JoinHostPort("localhost", port.Port) + "/benchmarks/playground", nil
}

func openBenchmarkPlayground(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", address)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
