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
)

type Config struct {
	Stdout    io.Writer
	Stderr    io.Writer
	Stdin     io.Reader
	LookupEnv func(string) (string, bool)
	Client    *http.Client
}

func Handler(cfg Config) func(context.Context, []string) error {
	if cfg.LookupEnv == nil {
		cfg.LookupEnv = os.LookupEnv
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
		cfg.Client = &http.Client{Timeout: 45 * time.Second}
	}
	return func(ctx context.Context, args []string) error {
		if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
			_, err := io.WriteString(cfg.Stdout, helpText)
			return err
		}
		base, _ := cfg.LookupEnv("BAS_BROWSER_API_URL")
		token, _ := cfg.LookupEnv("VROOLI_AGENT_IDENTITY_TOKEN")
		grant, _ := cfg.LookupEnv("VROOLI_BROWSER_GRANT_RECEIPT")
		if args[0] == "mcp" {
			return ServeMCP(ctx, cfg.Stdin, cfg.Stdout, base, token, grant, cfg.Client)
		}
		fs := flag.NewFlagSet("vrooli browser", flag.ContinueOnError)
		fs.SetOutput(cfg.Stderr)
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
		case "observe", "trace", "close", "act", "draft", "promote":
			if len(commandArgs) == 0 || strings.HasPrefix(commandArgs[0], "-") {
				return fmt.Errorf("%s requires one session ID", args[0])
			}
			sessionID, commandArgs = commandArgs[0], commandArgs[1:]
		}
		if err := fs.Parse(commandArgs); err != nil {
			return err
		}
		if strings.TrimSpace(base) == "" {
			return errors.New("BAS_BROWSER_API_URL must be injected by Agent Manager for authenticated browser access")
		}
		if strings.TrimSpace(token) == "" {
			return errors.New("this operation requires the Agent Manager-injected VROOLI_AGENT_IDENTITY_TOKEN; caller identity is never accepted as a command argument")
		}
		if strings.TrimSpace(grant) == "" {
			return errors.New("this operation requires Agent Manager-injected VROOLI_BROWSER_GRANT_RECEIPT")
		}
		u, err := url.Parse(strings.TrimRight(base, "/"))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return errors.New("api base must be an absolute http(s) URL")
		}
		var path, method string
		var body any
		pos := fs.Args()
		switch args[0] {
		case "capabilities":
			path, method = "/browser/capabilities/profile?required="+url.QueryEscape(required), http.MethodGet
		case "open":
			if startURL == "" {
				return errors.New("open requires --start-url")
			}
			// BAS derives the permission profile from trusted Agent Manager run
			// context. A caller may select a destination URL/backend, never the
			// authority profile.
			openBody := map[string]any{"start_url": startURL, "reuse_mode": mode}
			if backend != "" {
				openBody["backend"] = backend
			}
			path, method, body = "/browser/sessions", http.MethodPost, openBody
		case "observe", "trace", "close", "act", "draft", "promote":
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
		resp, err := cfg.Client.Do(req)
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

const helpText = `vrooli browser — use the BAS-owned browser session broker

Operations:
  mcp                                  Serve persistent stdio MCP tools
  capabilities [--required observe,control]  Preview the current grant and all backend limits before opening
  open --start-url URL [--backend managed|installed|user_attached] [--reuse-mode fresh|clean|reuse]
  observe SESSION_ID
  act SESSION_ID --instruction FILE
  trace SESSION_ID
  draft SESSION_ID --name FLOW --assertion FILE [--description TEXT]
  promote SESSION_ID --project-id PROJECT_ID --name FLOW --assertion FILE
  close SESSION_ID

Set BAS_BROWSER_API_URL and run under Agent Manager with VROOLI_AGENT_IDENTITY_TOKEN and VROOLI_BROWSER_GRANT_RECEIPT. Both values stay in the environment.
Caller identity is derived by the authenticated owner; it is not a CLI argument.
`
