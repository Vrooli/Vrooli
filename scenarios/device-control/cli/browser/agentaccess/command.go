// Package agentaccess operates the scoped browser session and its harnesses.
package agentaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"device-control/cli/browser/internal/api"
	"device-control/cli/browser/internal/appctx"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/cli-core/browserclient"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	identityTokenEnv   = "VROOLI_AGENT_IDENTITY_TOKEN"
	grantReceiptEnv    = "VROOLI_BROWSER_GRANT_RECEIPT"
	consentReceiptEnv  = "DEVICE_CONTROL_BROWSER_CONSENT_RECEIPT"
	approvalReceiptEnv = "DEVICE_CONTROL_BROWSER_APPROVAL_RECEIPT"
	maxRequestBytes    = 1 << 20
)

type Harness struct {
	ID               string   `json:"id"`
	Version          string   `json:"version"`
	Summary          string   `json:"summary"`
	ObservationModes []string `json:"observation_modes"`
	ActionVocabulary []string `json:"action_vocabulary"`
	EffectClasses    []string `json:"effect_classes"`
	ReplayFidelity   string   `json:"replay_fidelity"`
	InferenceRoles   []string `json:"inference_roles"`
	Upstream         string   `json:"upstream,omitempty"`
	PinnedVersion    string   `json:"pinned_version,omitempty"`
	Transport        string   `json:"transport"`
	Runtime          string   `json:"runtime,omitempty"`
	Cost             string   `json:"cost,omitempty"`
}

type Qualification struct {
	AdapterID string   `json:"adapter_id"`
	Outcome   string   `json:"outcome"`
	CheckedAt string   `json:"checked_at,omitempty"`
	Evidence  []string `json:"evidence,omitempty"`
	Limits    []string `json:"limits,omitempty"`
	Error     string   `json:"error,omitempty"`
}

type openInput struct {
	TabID          string `json:"tab_id,omitempty"`
	Backend        string `json:"backend,omitempty"`
	StartURL       string `json:"start_url,omitempty"`
	ReuseMode      string `json:"reuse_mode,omitempty"`
	ViewportWidth  int    `json:"viewport_width,omitempty"`
	ViewportHeight int    `json:"viewport_height,omitempty"`
}
type attachInput struct {
	PermissionRef string `json:"permission_ref,omitempty"`
	TabID         string `json:"tab_id,omitempty"`
}
type observeInput struct {
	PageID string `json:"page_id,omitempty"`
}
type actInput struct {
	Instruction json.RawMessage `json:"instruction"`
	TargetURL   string          `json:"target_url,omitempty"`
}
type promoteInput struct {
	draftTraceInput
	ProjectID string `json:"project_id,omitempty"`
}
type draftTraceInput struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Assertions  []json.RawMessage `json:"assertions"`
}
type openWire struct {
	openInput
	ConsentReceipt string `json:"consent_receipt,omitempty"`
}
type attachWire struct {
	attachInput
	ConsentReceipt  string `json:"consent_receipt,omitempty"`
	ApprovalReceipt string `json:"approval_receipt,omitempty"`
}
type actWire struct {
	actInput
	ApprovalReceipt string `json:"approval_receipt,omitempty"`
}

// Register binds direct browser commands to the scoped session broker.
// The manifest owns flags, argument validation and help.
func Register(ctx *appctx.Context, manifest *cliapp.Manifest) (cliapp.SubcommandGroup, error) {
	return manifest.BindGroup("browser", map[string]func(cliapp.RunContext) error{
		"capabilities": func(rc cliapp.RunContext) error {
			return doJSON(ctx, "GET", "/browser/capabilities/profile", nil, rc.Stdout())
		},
		"harness": func(rc cliapp.RunContext) error {
			return launchHarness(ctx, strings.TrimSpace(rc.Flag("session")), strings.TrimSpace(rc.Flag("adapter")), os.Stdin, rc.Stdout(), rc.Stderr())
		},
		"harnesses": func(rc cliapp.RunContext) error { return listHarnesses(ctx, rc.Stdout()) },
		"qualify": func(rc cliapp.RunContext) error {
			return qualify(ctx, strings.TrimSpace(rc.Flag("session")), strings.TrimSpace(rc.Flag("adapter")), rc.Stdout())
		},
		"BrowserSessionService.OpenSession":    func(rc cliapp.RunContext) error { return open(ctx, rc) },
		"BrowserSessionService.Observe":        existing(ctx, observe),
		"events":                               existing(ctx, events),
		"BrowserSessionService.Act":            existing(ctx, act),
		"BrowserSessionService.AttachSession":  existing(ctx, attach),
		"BrowserSessionService.DraftTrace":     existing(ctx, draftTrace),
		"BrowserSessionService.PromoteTrace":   existing(ctx, promote),
		"BrowserSessionService.ReplayWorkflow": existing(ctx, replayFlow),
		"BrowserSessionService.RunTask":        existing(ctx, sequence),
		"BrowserSessionService.ReadTrace":      existing(ctx, readSession("trace")),
		"elements":                             existing(ctx, readSession("accessibility-tree")),
		"task":                                 existing(ctx, runTask),
		"extensions-inventory": func(rc cliapp.RunContext) error {
			return doSessionMethod(ctx, rc.Flag("session"), http.MethodGet, "extensions/inventory", nil, rc.Stdout())
		},
		"extensions-install": func(rc cliapp.RunContext) error {
			payload := map[string]any{"artifact_ref": rc.Flag("artifact-ref"), "expected_digest": rc.Flag("expected-digest")}
			if scenario := strings.TrimSpace(rc.Flag("scenario")); scenario != "" {
				if rc.Flag("artifact-ref") != "" || rc.Flag("expected-digest") != "" {
					return errors.New("choose a scenario or an artifact reference and digest")
				}
				payload["scenario"] = scenario
			} else if rc.Flag("artifact-ref") == "" || rc.Flag("expected-digest") == "" {
				return errors.New("supply --scenario or both --artifact-ref and --expected-digest")
			}
			if value := strings.TrimSpace(rc.Flag("extension-id")); value != "" {
				payload["extension_id"] = value
			}
			return doSessionMethod(ctx, rc.Flag("session"), http.MethodPost, "extensions/install", payload, rc.Stdout())
		},
		"extensions-load":     extensionLifecycle(ctx, "load", http.MethodPost),
		"extensions-reload":   extensionLifecycle(ctx, "reload", http.MethodPost),
		"extensions-unload":   extensionLifecycle(ctx, "unload", http.MethodPost),
		"extensions-validate": extensionLifecycle(ctx, "validate", http.MethodGet),
		"extensions-open":     extensionAction(ctx, "open_popup"),
		"extensions-actions":  extensionAction(ctx, "discover"),
		"extensions-invoke":   extensionAction(ctx, ""),
		"BrowserSessionService.CloseSession": existing(ctx, func(ctx *appctx.Context, id string, _ cliapp.RunContext) error {
			return doTargetJSON(ctx, id, "close", nil, nil, browserclient.Output{})
		}),
	})
}

func extensionLifecycle(ctx *appctx.Context, operation, method string) func(cliapp.RunContext) error {
	return func(rc cliapp.RunContext) error {
		sessionID := strings.TrimSpace(rc.Flag("session"))
		extensionID := strings.TrimSpace(rc.Flag("extension"))
		if sessionID == "" || extensionID == "" {
			return errors.New("session and extension are required")
		}
		return doSessionMethod(ctx, sessionID, method, "/extensions/"+url.PathEscape(extensionID)+"/"+operation, nil, rc.Stdout())
	}
}

func doSessionMethod(ctx *appctx.Context, sessionID, method, suffix string, payload any, out io.Writer) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return errors.New("session is required")
	}
	return sendJSON(payload, browserclient.Output{JSON: out}, func(body []byte) (int, []byte, error) {
		return request(ctx, method, sessionPath(sessionID, strings.TrimPrefix(suffix, "/")), body)
	})
}

func doJSON(ctx *appctx.Context, method, path string, payload any, out io.Writer) error {
	return sendJSON(payload, browserclient.Output{JSON: out}, func(body []byte) (int, []byte, error) {
		return request(ctx, method, path, body)
	})
}

func doTargetJSON(ctx *appctx.Context, sessionID, operation string, native, ordinary any, out browserclient.Output) error {
	if targetID := workspaceTargetID(sessionID, operation); targetID != "" {
		credential, err := cliutil.ResolveWorkspaceTargetCredential(context.Background(), "browser", targetID)
		if err == nil {
			return sendJSON(native, out, func(body []byte) (int, []byte, error) {
				return api.Do(ctx, "POST", "/browser/workspace-targets/"+sessionID+"/"+operation, nil, body, map[string]string{
					cliutil.HeaderWorkspaceTargetCredential: credential.Token,
					"X-Vrooli-Browser-Grant-Receipt":        credential.GrantReceipt,
				})
			})
		}
		if !errors.Is(err, cliutil.ErrWorkspaceTargetCredentialMissing) {
			return err
		}
	}
	return sendJSON(ordinary, out, func(body []byte) (int, []byte, error) {
		return request(ctx, "POST", sessionPath(sessionID, operation), body)
	})
}

func workspaceTargetID(sessionID, operation string) string {
	if operation == "attach" {
		if canonicalUUID(sessionID) {
			return sessionID
		}
		return ""
	}
	parts := strings.Split(sessionID, ".")
	if len(parts) != 3 || parts[0] != "workspace" || !canonicalUUID(parts[1]) || !canonicalUUID(parts[2]) {
		return ""
	}
	return parts[1]
}

func canonicalUUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

func sendJSON(payload any, out browserclient.Output, send func([]byte) (int, []byte, error)) error {
	var body []byte
	var err error
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode browser request: %w", err)
		}
	}
	if len(body) > maxRequestBytes {
		return errors.New("browser request exceeds 1 MiB limit")
	}
	status, response, err := send(body)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return browserinteraction.ResponseError(status, response)
	}
	if len(response) == 0 && out.Screenshot == "" {
		return nil
	}
	return out.WriteResponse(response)
}

func readStrictRequest(flag, path string, target any) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("--%s is required", flag)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open browser request file: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRequestBytes+1))
	if err != nil {
		return fmt.Errorf("read browser request file: %w", err)
	}
	if len(data) == 0 || len(data) > maxRequestBytes {
		return errors.New("browser request file must contain 1 byte to 1 MiB")
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || (data[0] != '{' && data[0] != '[') {
		return fmt.Errorf("--%s requires a JSON object or array", flag)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("decode browser request file: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("--%s must contain exactly one JSON value", flag)
	}
	return nil
}

func sessionPath(sessionID, suffix string) string {
	return "/browser/sessions/" + url.PathEscape(sessionID) + "/" + suffix
}

func loadHarnesses(ctx *appctx.Context) ([]Harness, error) {
	status, body, err := request(ctx, "GET", "/browser/harnesses", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, browserinteraction.ResponseError(status, body)
	}
	var result []Harness
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, errors.New("invalid Device Control harness registry")
	}
	return result, nil
}

func listHarnesses(ctx *appctx.Context, out io.Writer) error {
	result, err := loadHarnesses(ctx)
	if err != nil {
		return err
	}
	return printJSON(out, result)
}

func qualify(ctx *appctx.Context, sessionID, adapterID string, out io.Writer) error {
	if sessionID == "" || adapterID == "" {
		return errors.New("browser qualify requires --session and --adapter")
	}
	if !browserinteraction.ValidSessionID(sessionID) || !safePathSegment(adapterID) {
		return errors.New("session and adapter IDs may contain only letters, numbers, period, underscore, and hyphen")
	}
	path := "/browser/sessions/" + url.PathEscape(sessionID) + "/harnesses/" + url.PathEscape(adapterID) + "/qualify"
	status, body, err := request(ctx, "POST", path, nil)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return browserinteraction.ResponseError(status, body)
	}
	var result Qualification
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("decode Device Control harness qualification: %w", err)
	}
	return printJSON(out, result)
}

func request(ctx *appctx.Context, method, path string, body []byte) (int, []byte, error) {
	headers, err := brokerHeaders()
	if err != nil {
		return 0, nil, err
	}
	return api.Do(ctx, method, path, nil, body, headers)
}

func brokerHeaders() (map[string]string, error) {
	identityToken := strings.TrimSpace(os.Getenv(identityTokenEnv))
	if identityToken == "" {
		return nil, fmt.Errorf("Agent Manager browser access requires %s", identityTokenEnv)
	}
	if cliutil.IsWorkspaceTargetCredential(identityToken) {
		return nil, errors.New("ordinary Agent Manager browser identity is required")
	}
	grantReceipt := strings.TrimSpace(os.Getenv(grantReceiptEnv))
	if grantReceipt == "" {
		var err error
		grantReceipt, err = cliutil.ResolveBrowserGrant(context.Background(), identityToken)
		if err != nil {
			return nil, err
		}
	}
	return map[string]string{
		"X-Agent-Identity-Token":         identityToken,
		"X-Vrooli-Browser-Grant-Receipt": grantReceipt,
	}, nil
}

func printJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func safePathSegment(value string) bool {
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return value != "" && value != "." && value != ".."
}

func extensionAction(ctx *appctx.Context, fixed string) func(cliapp.RunContext) error {
	return existing(ctx, func(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
		extension := strings.TrimSpace(rc.Flag("extension"))
		if extension == "" {
			return errors.New("extension is required")
		}
		action := fixed
		if action == "" {
			action = strings.TrimSpace(rc.Flag("action"))
			if action == "" || action == "discover" || action == "open_popup" || strings.HasPrefix(action, "popup_") {
				return errors.New("choose a declared worker action")
			}
		}
		payload := map[string]any{"action": action}
		if fixed == "" && rc.FlagProvided("args") {
			var args map[string]any
			if err := json.Unmarshal([]byte(rc.Flag("args")), &args); err != nil || args == nil {
				return errors.New("--args must be a JSON object")
			}
			payload["args"] = args
		}
		return doSessionMethod(ctx, id, http.MethodPost, "extensions/"+url.PathEscape(extension)+"/action", payload, rc.Stdout())
	})
}
