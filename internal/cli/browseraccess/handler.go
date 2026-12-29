// Package browseraccess provides the `vrooli browser` client for Device Control’s
// existing managed-session broker. It never opens a local browser itself.
package browseraccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/cli-core/browserclient"
	"github.com/vrooli/cli-core/cliutil"
)

type Config struct {
	Stdout         io.Writer
	Stderr         io.Writer
	Stdin          io.Reader
	LookupEnv      func(string) (string, bool)
	ResolveGrant   func(context.Context, string) (string, error)
	ResolveToken   func(context.Context) (string, error)
	ResolveConsole func(context.Context) (string, error)
	ResolveBase    func(context.Context) (string, error)
	Client         *http.Client
}

// A missing managed session is different from a publisher refusing access.
// Do not suggest fabricating credentials or changing the configured backend.
func missingBrowserContext(variable string) error {
	hint := "Use a signed Agent Manager session with managed browsing enabled. Custom access uses browser.agent. Personal tabs require separate sharing."
	if variable == "DEVICE_CONTROL_API_BASE_URL" {
		hint = "Check Agent Manager discovery of device-control for this granted run."
	}
	return fmt.Errorf("%s %s must be injected by Agent Manager for authenticated browser access. Do not set it manually. For research, check the current harness for an already authorized browser tool or continue with another permitted source. Respect site restrictions and explicit denials. If this page is essential, ask for a shareable excerpt or an explicitly shared tab. Run prompt-manager skill read browser-agent-access", hint, variable)
}

func Handler(cfg Config) func(context.Context, []string) error {
	if cfg.LookupEnv == nil {
		cfg.LookupEnv = os.LookupEnv
		if cfg.ResolveGrant == nil {
			cfg.ResolveGrant = cliutil.ResolveBrowserGrant
		}
		if cfg.ResolveBase == nil {
			cfg.ResolveBase = func(ctx context.Context) (string, error) {
				base, err := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "device-control"})
				if err != nil {
					return "", fmt.Errorf("locate Device Control: %w", err)
				}
				return base, nil
			}
		}
		if cfg.ResolveToken == nil {
			cfg.ResolveToken = cliutil.ResolveAgentCredential
		}
	}
	if cfg.ResolveConsole == nil {
		cfg.ResolveConsole = func(ctx context.Context) (string, error) {
			return cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "web-console"})
		}
	}
	if cfg.Stdout == nil {
		cfg.Stdout = io.Discard
	}
	if cfg.Stdin == nil {
		cfg.Stdin = os.Stdin
	}
	if cfg.Stderr == nil {
		cfg.Stderr = io.Discard
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return func(ctx context.Context, args []string) error {
		if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
			_, err := io.WriteString(cfg.Stdout, helpText)
			return err
		}
		base, _ := cfg.LookupEnv("DEVICE_CONTROL_API_BASE_URL")
		token, _ := cfg.LookupEnv("VROOLI_AGENT_IDENTITY_TOKEN")
		if cfg.ResolveToken != nil {
			// A long-running harness environment keeps its original launch token.
			// Ask the local Agent Manager authority for the current ordinary
			// identity so browser sessions carry a live credential and expiry.
			resolved, resolveErr := cfg.ResolveToken(ctx)
			if resolveErr != nil {
				if cliutil.CredentialNotResolved(resolveErr) {
					return resolveErr
				}
			} else if strings.TrimSpace(resolved) != "" {
				token = resolved
			}
		}
		grant, _ := cfg.LookupEnv("VROOLI_BROWSER_GRANT_RECEIPT")
		if strings.TrimSpace(token) != "" {
			var err error
			if strings.TrimSpace(grant) == "" && cfg.ResolveGrant != nil {
				grant, err = cfg.ResolveGrant(ctx, token)
				if err != nil {
					return err
				}
			}
			if strings.TrimSpace(base) == "" && strings.TrimSpace(grant) != "" && cfg.ResolveBase != nil {
				base, err = cfg.ResolveBase(ctx)
				if err != nil {
					return err
				}
			}
		}
		if args[0] == "mcp" {
			return serveMCP(ctx, cfg.Stdin, cfg.Stdout, base, token, grant, cfg.Client, cfg.ResolveConsole)
		}
		fs := flag.NewFlagSet("vrooli browser", flag.ContinueOnError)
		fs.SetOutput(cfg.Stderr)
		var requestFile string
		fs.StringVar(&requestFile, "request-file", "-", "browser task JSON file or - for stdin")
		var screenshot, startURL, backend, mode, instruction, flowName, description, projectID, assertion, required string
		var workflowID, nodeID, selector, parameters string
		var version int
		switch args[0] {
		case "validate", "repair", "replay":
			fs.StringVar(&workflowID, "workflow-id", "", "saved workflow ID")
			fs.IntVar(&version, "workflow-version", 0, "exact saved revision")
		}
		if args[0] == "repair" {
			fs.StringVar(&nodeID, "node-id", "", "click or input step to repair")
			fs.StringVar(&selector, "selector", "", "replacement stable CSS selector")
		}
		if args[0] == "replay" {
			fs.StringVar(&parameters, "parameters", "", "JSON file mapping replay input names to strings")
		}
		var scenario, route string
		var width, height int
		if args[0] == "screenshot" || args[0] == "lighthouse" {
			fs.StringVar(&scenario, "scenario", "", "local scenario UI")
		}
		if args[0] == "screenshot" {
			fs.StringVar(&route, "path", "", "route within the local UI")
			fs.StringVar(&startURL, "url", "", "page to capture")
			fs.IntVar(&width, "width", 0, "viewport width")
			fs.IntVar(&height, "height", 0, "viewport height")
		}
		if args[0] == "observe" || args[0] == "screenshot" {
			fs.StringVar(&screenshot, "out", "", "save the screenshot to a new local file")
		}
		var articleURL string
		if args[0] == "observe" {
			fs.StringVar(&articleURL, "article-url", "", "read only visible authored paragraphs on this exact shared page")
		}
		var sharedTab string
		if args[0] == "open" {
			fs.Func("shared-tab", "UUID of the Chrome tab already shared", func(value string) error {
				id, err := uuid.Parse(value)
				if err != nil || len(value) != 36 || id == uuid.Nil {
					return errors.New("expected a shared tab UUID")
				}
				sharedTab = id.String()
				return nil
			})
		}
		fs.StringVar(&startURL, "start-url", "", "initial URL checked by the permission owner")
		fs.StringVar(&backend, "backend", "", "browser backend allowed by the current session")
		fs.StringVar(&mode, "reuse-mode", "fresh", "fresh, clean, or reuse")
		fs.StringVar(&instruction, "instruction", "", "file containing a typed JSON instruction")
		fs.StringVar(&flowName, "name", "", "required flow name for trace draft or promotion")
		fs.StringVar(&description, "description", "", "optional flow description for trace draft or promotion")
		fs.StringVar(&projectID, "project-id", "", "write to an approved project instead of this run")
		fs.StringVar(&assertion, "assertion", "", "path to JSON array of typed ASSERT actions for promotion")
		fs.StringVar(&required, "required", "observe", "comma-separated capabilities required for backend negotiation")
		commandArgs := args[1:]
		sessionID := ""
		switch args[0] {
		case "elements", "observe", "lighthouse", "trace", "close", "act", "task", "draft", "promote", "validate", "repair", "replay":
			if len(commandArgs) == 0 || strings.HasPrefix(commandArgs[0], "-") {
				return fmt.Errorf("%s requires one session ID", args[0])
			}
			sessionID, commandArgs = commandArgs[0], commandArgs[1:]
		}
		if err := fs.Parse(commandArgs); err != nil {
			return err
		}
		if strings.TrimSpace(token) == "" {
			return missingBrowserContext("VROOLI_AGENT_IDENTITY_TOKEN")
		}
		if strings.TrimSpace(grant) == "" {
			return missingBrowserContext("VROOLI_BROWSER_GRANT_RECEIPT")
		}
		if strings.TrimSpace(base) == "" {
			return missingBrowserContext("DEVICE_CONTROL_API_BASE_URL")
		}

		endpoint, err := browserEndpoint(base)
		if err != nil {
			return err
		}
		var path, method string
		var body any
		var chrome *chromeSession
		client := cfg.Client
		pos := fs.Args()
		switch args[0] {
		case "screenshot":
			if len(pos) > 0 || backend != "" || mode != "fresh" || screenshot == "" {
				return errors.New("screenshot requires --out NEW_FILE and uses an isolated browser")
			}
			target, err := screenshotTarget(ctx, startURL, scenario, route)
			if err != nil {
				return err
			}
			b := brokerClient{baseURL: endpoint, token: token, grant: grant, client: client}
			data, err := b.screenshot(ctx, target, width, height)
			if err != nil {
				return err
			}
			return (browserclient.Output{JSON: cfg.Stdout, Screenshot: screenshot}).WriteResponse(data)
		case "capabilities":
			path, method = "/browser/capabilities/profile?required="+url.QueryEscape(required), http.MethodGet
		case "open":
			if sharedTab != "" && (backend != "chrome" || startURL != "") {
				return errors.New("--shared-tab requires --backend chrome and cannot be combined with --start-url")
			}
			if backend == "auto" {
				backend = ""
			}
			if startURL == "" && backend != "chrome" {
				return errors.New("open requires --start-url")
			}
			if backend == "" && startURL != "" {
				// Prefer the person's real Chrome tab when a configured host
				// can serve this run; otherwise fall back to the managed broker.
				if availability, probeErr := probeChrome(ctx, client, cfg.ResolveConsole, token); probeErr == nil && availability.Available {
					backend = "chrome"
				}
			}
			if backend == "chrome" {
				if len(pos) != 0 || mode != "fresh" {
					return errors.New("chrome manages session reuse automatically and accepts no positional arguments")
				}
				isolated := *cfg.Client
				client = &isolated
				client.Jar = nil
				client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
				chrome, err = connectChrome(ctx, client, cfg.ResolveConsole, token, startURL, sharedTab)
				if err != nil {
					return err
				}
				if startURL == "" {
					break
				}
				path, method = "/browser/sessions/"+chrome.SessionID+"/task", http.MethodPost
				body = map[string]string{"operation": "navigate", "url": startURL}
				break
			}
			// Device Control derives the permission profile from trusted Agent Manager run
			// context. A caller may select a destination URL/backend, never the
			// authority profile.
			openBody := map[string]any{"start_url": startURL, "reuse_mode": mode}
			if backend != "" {
				openBody["backend"] = backend
			}
			path, method, body = "/browser/sessions", http.MethodPost, openBody
		case "elements", "observe", "lighthouse", "trace", "close", "act", "task", "draft", "promote", "validate", "repair", "replay":
			if len(pos) != 0 {
				return fmt.Errorf("unexpected positional arguments for %s", args[0])
			}
			if !browserinteraction.ValidSessionID(sessionID) {
				return errors.New("invalid browser session ID")
			}
			path = "/browser/sessions/" + sessionID
			switch args[0] {
			case "elements":
				path += "/accessibility-tree"
				method = http.MethodGet
			case "observe":
				path += "/observe"
				method = http.MethodPost
				body = map[string]any{}
				if articleURL != "" {
					if screenshot != "" {
						return errors.New("article observation excludes screenshots")
					}
					body = map[string]string{"article_url": articleURL}
				}
			case "lighthouse":
				if strings.TrimSpace(scenario) == "" {
					return errors.New("lighthouse requires --scenario NAME for the current local page")
				}
				var extra bool
				fs.Visit(func(f *flag.Flag) {
					if f.Name != "scenario" {
						extra = true
					}
				})
				if extra {
					return errors.New("lighthouse accepts only the current session ID and --scenario NAME")
				}
				path += "/lighthouse"
				method, body = http.MethodPost, object{"scenario": scenario}
			case "trace":
				path += "/trace"
				method = http.MethodGet
			case "close":
				path += "/close"
				method = http.MethodPost
				body = map[string]any{}
			case "task":
				input := cfg.Stdin
				if requestFile != "-" {
					file, err := os.Open(requestFile)
					if err != nil {
						return err
					}
					defer file.Close()
					input = file
				}
				task, err := readBrowserTask(input)
				if err != nil {
					return err
				}
				if _, batch := task.(browserinteraction.Sequence); batch {
					path += "/sequence"
				} else {
					path += "/task"
				}
				method, body = http.MethodPost, task
			case "act":
				if instruction == "" {
					return errors.New("act requires --instruction <json-file>")
				}
				data, e := os.ReadFile(instruction)
				if e != nil {
					return e
				}
				var decoded json.RawMessage
				if e = json.Unmarshal(data, &decoded); e != nil {
					return fmt.Errorf("instruction file: %w", e)
				}
				path += "/act"
				method = http.MethodPost
				body = map[string]any{"instruction": decoded}
			case "promote", "draft":
				if strings.TrimSpace(flowName) == "" || assertion == "" {
					return fmt.Errorf("%s requires --name and --assertion <json-array-file>", args[0])
				}
				fields := object{"name": flowName, "description": description}
				var explicitProject bool
				fs.Visit(func(f *flag.Flag) {
					if f.Name == "project-id" {
						explicitProject = true
					}
				})
				if explicitProject {
					if args[0] != "promote" {
						return errors.New("draft does not accept --project-id")
					}
					if strings.TrimSpace(projectID) == "" {
						return errors.New("--project-id cannot be blank")
					}
					fields["project_id"] = projectID
				}
				var checks []any
				if err := readWorkflowJSON(assertion, &checks); err != nil || len(checks) == 0 {
					return errors.New("assertion file must contain a non-empty JSON array of typed assertions")
				}
				fields["assertions"] = checks
				if err := rejectAuthorityArguments(fields); err != nil {
					return err
				}
				path += "/trace/" + args[0]
				method, body = http.MethodPost, fields
			case "validate", "repair", "replay":
				if projectID != "" {
					return errors.New("--project-id only applies to promote")
				}
				fields := object{"workflow_id": workflowID, "workflow_version": float64(version)}
				if args[0] == "repair" {
					fields["node_id"], fields["selector"] = nodeID, selector
				}
				if parameters != "" {
					var inputs object
					if err := readWorkflowJSON(parameters, &inputs); err != nil || inputs == nil {
						return errors.New("parameters file must contain a JSON object of strings")
					}
					fields["parameters"] = inputs
				}
				suffix, err := workflowPath(args[0], fields)
				if err != nil {
					return err
				}
				path += "/" + suffix
				method, body = http.MethodPost, fields
			}
		default:
			return fmt.Errorf("unknown browser operation %q\n%s", args[0], helpText)
		}
		if chrome != nil && path == "" {
			return json.NewEncoder(cfg.Stdout).Encode(chrome)
		}
		b := brokerClient{baseURL: endpoint, token: token, grant: grant, client: client}
		data, err := b.request(ctx, method, path, body)
		if err != nil {
			return err
		}
		if chrome != nil {
			var action struct {
				SessionID string `json:"session_id"`
				Outcome   struct {
					Success bool `json:"success"`
				} `json:"outcome"`
			}
			if json.Unmarshal(data, &action) != nil || action.SessionID != chrome.SessionID || !action.Outcome.Success {
				return errors.New("Chrome navigation was not confirmed by Device Control")
			}
			return json.NewEncoder(cfg.Stdout).Encode(chrome)
		}
		if len(data) == 0 {
			return nil
		}
		if err := (browserclient.Output{JSON: cfg.Stdout, Screenshot: screenshot}).WriteResponse(data); err != nil {
			return err
		}
		if _, batch := body.(browserinteraction.Sequence); batch {
			var result struct {
				Completed bool `json:"completed"`
			}
			if json.Unmarshal(data, &result) != nil || !result.Completed {
				return errors.New("browser sequence stopped early; inspect steps before continuing")
			}
		}
		return nil
	}
}

func readWorkflowJSON(path string, dest any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	const limit = 1 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return err
	}
	if len(b) > limit {
		return errors.New("workflow input exceeds 1 MiB")
	}
	return json.Unmarshal(b, dest)
}

// Workflow IDs belong only in the route. Device Control rejects duplicated selectors in the body.
func workflowPath(action string, fields object) (string, error) {
	id, _ := fields["workflow_id"].(string)
	v, _ := fields["workflow_version"].(float64)
	if !browserinteraction.ValidSessionID(id) || v < 1 || v > 2147483647 || v != float64(int32(v)) {
		return "", errors.New("a valid workflow ID and positive integer workflow version are required")
	}
	if action == "repair" {
		node, _ := fields["node_id"].(string)
		selector, _ := fields["selector"].(string)
		if strings.TrimSpace(node) == "" || strings.TrimSpace(selector) == "" {
			return "", errors.New("repair requires a node ID and a replacement selector")
		}
	}
	if raw, ok := fields["parameters"]; ok {
		inputs, ok := raw.(object)
		if !ok {
			return "", errors.New("parameters must be an object")
		}
		for k, value := range inputs {
			if _, ok := value.(string); !ok || strings.TrimSpace(k) == "" {
				return "", errors.New("replay parameters must map input names to strings")
			}
		}
		if err := rejectAuthorityArguments(inputs); err != nil {
			return "", err
		}
	}
	delete(fields, "workflow_id")
	return "workflows/" + id + "/" + action, nil
}

// Device Control owns the operation vocabulary and validates each operation against the live lease.
func readBrowserTask(input io.Reader) (any, error) {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("browser task exceeds 1 MiB")
	}
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '[' {
		var batch browserinteraction.Sequence
		reader := json.NewDecoder(bytes.NewReader(data))
		reader.DisallowUnknownFields()
		if reader.Decode(&batch.Steps) != nil || reader.Decode(new(any)) != io.EOF {
			return nil, errors.New("expected an array of browser actions")
		}
		return batch, batch.Validate()
	}
	var task browserinteraction.Task
	reader := json.NewDecoder(bytes.NewReader(data))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&task); err != nil || reader.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected one browser task with documented fields")
	}
	if err := task.Validate(); err != nil {
		return nil, err
	}
	return &task, nil
}

const helpText = `vrooli browser — open an isolated browser or use a shared tab

Operations:
  mcp                                  Serve persistent stdio MCP tools
  capabilities [--required observe,control]  Preview the current grant and all backend limits before opening
  open --start-url URL [--backend auto|chrome|managed|installed|user_attached] [--reuse-mode fresh|clean|reuse]
      Defaults to auto: uses the opted-in Chrome host through Web Console when available, otherwise an isolated browser.
  open --backend chrome --shared-tab UUID Attach to that shared tab without navigating
  open --backend chrome [--start-url URL] Require the opted-in Chrome host through Web Console
  screenshot (--url URL | --scenario NAME [--path /route]) --out NEW_FILE [--width PX --height PX]
  elements SESSION_ID                    Read the page by role, name and short-lived reference
  observe SESSION_ID [--out NEW_FILE | --article-url EXACT_HTTPS_URL]
  lighthouse SESSION_ID --scenario NAME   Measure one anonymous load of the current declared local page
  task SESSION_ID [--request-file FILE]   Read one task or an array of 1–25 actions. One request, stops on first failure.
      Example: echo '{"operation":"click","ref":"e3"}' | vrooli browser task SESSION_ID
  act SESSION_ID --instruction FILE
  trace SESSION_ID
  draft SESSION_ID --name FLOW --assertion FILE [--description TEXT]
  promote SESSION_ID --name FLOW --assertion FILE [--project-id APPROVED_PROJECT]
  validate SESSION_ID --workflow-id ID --workflow-version N
  repair SESSION_ID --workflow-id ID --workflow-version N --node-id ID --selector CSS
  replay SESSION_ID --workflow-id ID --workflow-version N [--parameters FILE]
  close SESSION_ID

For a reusable flow, use stable selectors in a fresh managed session. Observe after
each action, including the opening navigation. Pass a check per action in a JSON array, for example
[{"type":"ACTION_TYPE_ASSERT","assert":{"selector":"#done","mode":"ASSERTION_MODE_VISIBLE"}}].
Draft previews the result. Promote saves it privately for this run unless you
choose an approved project. Validate or repair a private revision before replay.
Repair changes one click or input selector and saves a new revision. Supply
required replay inputs as a JSON object of strings. Keep secrets out of inputs.

Eligible agents prefer the user's connected Chrome tab when it is available and
fall back to an isolated browser otherwise. Explicit personal tabs require sharing.
Caller identity is derived by the authenticated owner.
`

// browserEndpoint accepts only an origin so signed requests cannot be routed
// through a caller-supplied path, query or embedded credentials.
func browserEndpoint(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" {
		return "", errors.New("DEVICE_CONTROL_API_BASE_URL must be an absolute HTTP(S) origin")
	}
	return u.Scheme + "://" + u.Host + "/api/v1", nil
}
