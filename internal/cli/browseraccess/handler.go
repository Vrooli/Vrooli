// Package browseraccess provides the `vrooli browser` client for BAS's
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

	"github.com/vrooli/cli-core/cliutil"
)

type Config struct {
	Stdout         io.Writer
	Stderr         io.Writer
	Stdin          io.Reader
	LookupEnv      func(string) (string, bool)
	ResolveGrant   func(context.Context, string) (string, error)
	ResolveConsole func(context.Context) (string, error)
	ResolveBase    func(context.Context) (string, error)
	Client         *http.Client
}

// A missing managed session is different from a publisher refusing access.
// Do not suggest fabricating credentials or changing the configured backend.
func missingBrowserContext(variable string) error {
	hint := "Use a signed Agent Manager session with managed browsing enabled. Custom access uses browser.agent. Personal tabs require separate sharing."
	if variable == "BAS_BROWSER_API_URL" {
		hint = "Check Agent Manager discovery of browser-automation-studio for this granted run."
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
				base, err := cliutil.ResolveScenarioAPIBaseURL(ctx, cliutil.ScenarioAPIBaseOptions{Target: "browser-automation-studio"})
				if err != nil {
					return "", fmt.Errorf("locate Browser Automation Studio: %w", err)
				}
				return base + "/api/v1", nil
			}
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
		base, _ := cfg.LookupEnv("BAS_BROWSER_API_URL")
		token, _ := cfg.LookupEnv("VROOLI_AGENT_IDENTITY_TOKEN")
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
			return ServeMCP(ctx, cfg.Stdin, cfg.Stdout, base, token, grant, cfg.Client)
		}
		fs := flag.NewFlagSet("vrooli browser", flag.ContinueOnError)
		fs.SetOutput(cfg.Stderr)
		var requestFile string
		fs.StringVar(&requestFile, "request-file", "-", "browser task JSON file or - for stdin")
		var startURL, backend, mode, instruction, flowName, description, projectID, assertion, required string
		fs.StringVar(&startURL, "start-url", "", "initial URL checked by the permission owner")
		fs.StringVar(&backend, "backend", "", "requested BAS backend; the permission owner must authorize and qualify it")
		fs.StringVar(&mode, "reuse-mode", "fresh", "fresh, clean, or reuse")
		fs.StringVar(&instruction, "instruction", "", "path to a JSON BAS compiled instruction for act")
		fs.StringVar(&flowName, "name", "", "required flow name for trace draft or promotion")
		fs.StringVar(&description, "description", "", "optional flow description for trace draft or promotion")
		fs.StringVar(&projectID, "project-id", "", "project scope intent for trace promotion; BAS still requires an owner-verified scope receipt")
		fs.StringVar(&assertion, "assertion", "", "path to JSON array of typed ASSERT actions for promotion")
		fs.StringVar(&required, "required", "observe", "comma-separated capabilities required for backend negotiation")
		commandArgs := args[1:]
		sessionID := ""
		switch args[0] {
		case "observe", "trace", "close", "act", "task", "draft", "promote":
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
			return missingBrowserContext("BAS_BROWSER_API_URL")
		}

		u, err := url.Parse(strings.TrimRight(base, "/"))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return errors.New("api base must be an absolute http(s) URL")
		}
		var path, method string
		var body any
		var chrome *chromeSession
		client := cfg.Client
		pos := fs.Args()
		switch args[0] {
		case "capabilities":
			path, method = "/browser/capabilities/profile?required="+url.QueryEscape(required), http.MethodGet
		case "open":
			if startURL == "" {
				return errors.New("open requires --start-url")
			}
			if backend == "chrome" {
				if len(pos) != 0 || mode != "fresh" {
					return errors.New("chrome manages session reuse automatically and accepts only --start-url")
				}
				isolated := *cfg.Client
				client = &isolated
				client.Jar = nil
				client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
				chrome, err = connectChrome(ctx, client, cfg.ResolveConsole, token, startURL)
				if err != nil {
					return err
				}
				path, method = "/browser/sessions/"+chrome.SessionID+"/task", http.MethodPost
				body = map[string]string{"operation": "navigate", "url": startURL}
				break
			}
			// BAS derives the permission profile from trusted Agent Manager run
			// context. A caller may select a destination URL/backend, never the
			// authority profile.
			openBody := map[string]any{"start_url": startURL, "reuse_mode": mode}
			if backend != "" {
				openBody["backend"] = backend
			}
			path, method, body = "/browser/sessions", http.MethodPost, openBody
		case "observe", "trace", "close", "act", "task", "draft", "promote":
			if len(pos) != 0 {
				return fmt.Errorf("unexpected positional arguments for %s", args[0])
			}
			sid := url.PathEscape(sessionID)
			path = "/browser/sessions/" + sid
			switch args[0] {
			case "observe":
				path += "/observe"
				method = http.MethodPost
				body = map[string]any{}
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
				path += "/task"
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
			case "promote":
				if projectID == "" || flowName == "" || assertion == "" {
					return errors.New("promote requires --project-id, --name, and --assertion <json-array-file>")
				}
				data, e := os.ReadFile(assertion)
				if e != nil {
					return e
				}
				var checks json.RawMessage
				if e = json.Unmarshal(data, &checks); e != nil {
					return fmt.Errorf("assertion file: %w", e)
				}
				path += "/trace/promote"
				method = http.MethodPost
				body = map[string]any{"project_id": projectID, "name": flowName, "description": description, "assertions": checks}
			case "draft":
				if projectID != "" {
					return errors.New("draft does not accept --project-id; it compiles an unsaved trace preview")
				}
				if flowName == "" || assertion == "" {
					return errors.New("draft requires --name and --assertion <json-array-file>")
				}
				data, e := os.ReadFile(assertion)
				if e != nil {
					return e
				}
				var checks json.RawMessage
				if e = json.Unmarshal(data, &checks); e != nil {
					return fmt.Errorf("assertion file: %w", e)
				}
				path += "/trace/draft"
				method = http.MethodPost
				body = map[string]any{"name": flowName, "description": description, "assertions": checks}
			}
		default:
			return fmt.Errorf("unknown browser operation %q\n%s", args[0], helpText)
		}
		var payload io.Reader
		if body != nil {
			data, e := json.Marshal(body)
			if e != nil {
				return e
			}
			payload = bytes.NewReader(data)
		}
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, payload)
		if err != nil {
			return err
		}
		req.Header.Set("X-Agent-Identity-Token", token)
		req.Header.Set("X-Vrooli-Browser-Grant-Receipt", grant)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("BAS browser broker request: %w", err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return err
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			// Error bodies are untrusted target/server content and can echo run
			// credentials or project/session authority. Keep the CLI error opaque.
			return fmt.Errorf("BAS browser broker returned HTTP %d", resp.StatusCode)
		}
		if chrome != nil {
			var action struct {
				SessionID string `json:"session_id"`
				Outcome   struct {
					Success bool `json:"success"`
				} `json:"outcome"`
			}
			if json.Unmarshal(data, &action) != nil || action.SessionID != chrome.SessionID || !action.Outcome.Success {
				return errors.New("Chrome navigation was not confirmed by BAS")
			}
			return json.NewEncoder(cfg.Stdout).Encode(chrome)
		}
		if len(data) == 0 {
			return nil
		}
		// The CLI and MCP surfaces share the same rule: session grant/profile
		// and identity evidence stay in trusted run context, not model-visible
		// output. Keep ordinary Broker response fields for the caller.
		var response any
		if json.Unmarshal(data, &response) == nil {
			if safe, marshalErr := json.Marshal(redactAuthorityFields(response)); marshalErr == nil {
				data = safe
			}
		}
		var pretty bytes.Buffer
		if json.Indent(&pretty, data, "", "  ") == nil {
			data = pretty.Bytes()
		}
		_, err = fmt.Fprintln(cfg.Stdout, string(data))
		return err
	}
}

// BAS owns the operation vocabulary and validates each operation against the live lease.
func readBrowserTask(input io.Reader) (map[string]any, error) {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("browser task exceeds 1 MiB")
	}
	var task map[string]any
	if err := json.Unmarshal(data, &task); err != nil {
		return nil, fmt.Errorf("browser task JSON: %w", err)
	}
	op, _ := task["operation"].(string)
	if strings.TrimSpace(op) == "" {
		return nil, errors.New("browser task requires operation")
	}
	if err := rejectAuthorityArguments(task); err != nil {
		return nil, err
	}
	return task, nil
}

const helpText = `vrooli browser — use the BAS-owned browser session broker

Operations:
  mcp                                  Serve persistent stdio MCP tools
  capabilities [--required observe,control]  Preview the current grant and all backend limits before opening
  open --start-url URL [--backend managed|installed|user_attached] [--reuse-mode fresh|clean|reuse]
  open --backend chrome --start-url URL   Use the opted-in Chrome host through Web Console
  observe SESSION_ID
  task SESSION_ID [--request-file FILE]   Read BAS task JSON from stdin or a file (1 MiB max)
      Example: echo '{"operation":"click","selector":"button#go"}' | vrooli browser task SESSION_ID
  act SESSION_ID --instruction FILE
  trace SESSION_ID
  draft SESSION_ID --name FLOW --assertion FILE [--description TEXT]
  promote SESSION_ID --project-id PROJECT_ID --name FLOW --assertion FILE
  close SESSION_ID

Eligible agents get an isolated browser on demand. Personal tabs require explicit sharing.
Caller identity is derived by the authenticated owner; it is not a CLI argument.
`
