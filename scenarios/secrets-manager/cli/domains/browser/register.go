package browser

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliapp"
)

type openRequest struct {
	GrantID         string            `json:"grant_id"`
	ItemID          string            `json:"item_id"`
	Origin          string            `json:"origin"`
	Account         string            `json:"account"`
	TargetURL       string            `json:"target_url,omitempty"`
	Selectors       map[string]string `json:"selectors"`
	SubmitSelector  string            `json:"submit_selector,omitempty"`
	SuccessSelector string            `json:"success_selector,omitempty"`
	Allowed         []string          `json:"allowed_operations"`
	DurationSeconds int               `json:"duration_seconds"`
	Exposure        string            `json:"exposure_class"`
}

type actionRequest struct {
	Action string `json:"action"`
}

type browserResult struct {
	SessionID      string   `json:"session_id,omitempty"`
	Status         string   `json:"status,omitempty"`
	Origin         string   `json:"origin,omitempty"`
	Account        string   `json:"account,omitempty"`
	DocumentID     string   `json:"document_id,omitempty"`
	ExposureClass  string   `json:"exposure_class,omitempty"`
	ExpiresAt      string   `json:"expires_at,omitempty"`
	ClearedFields  []string `json:"cleared_fields,omitempty"`
	RecordCount    *int     `json:"record_count,omitempty"`
	OperationClass string   `json:"operation_class,omitempty"`
}

// Register exposes only the established Secrets Manager protected-session
// routes. The route returns metadata and operation receipts; it never returns
// plaintext credentials or the private Device Control lease.
func Register(core *cliapp.ScenarioApp, manifest []byte) cliapp.SubcommandGroup {
	group, err := cliapp.LoadFromManifestPrimitives(manifest, "browser", map[string]cliapp.PrimitiveHandler{
		"browser.open":  cliapp.Action(open(core), report),
		"browser.act":   cliapp.Action(act(core), report),
		"browser.close": cliapp.Action(closeSession(core), report),
	})
	if err != nil {
		panic(fmt.Sprintf("browser: load from manifest: %v", err))
	}
	return group
}

func open(core *cliapp.ScenarioApp) func(cliapp.OperationContext) (browserResult, error) {
	return func(ctx cliapp.OperationContext) (browserResult, error) {
		if (ctx.Flag("grant-id") != "" || ctx.Flag("item-id") != "" || ctx.Flag("account") != "") && (ctx.Flag("grant-id") == "" || ctx.Flag("item-id") == "" || ctx.Flag("account") == "") {
			return browserResult{}, fmt.Errorf("specify --grant-id, --item-id and --account together or omit all three for an exact run grant")
		}
		selectors, err := parseSelectors(ctx.Flag("selectors"))
		if err != nil {
			return browserResult{}, err
		}
		allowed := []string{"login"}
		if strings.TrimSpace(ctx.Flag("submit-selector")) != "" {
			allowed = append(allowed, "submit")
		}
		payload := openRequest{
			GrantID: ctx.Flag("grant-id"), ItemID: ctx.Flag("item-id"), Origin: ctx.Flag("origin"),
			Account: ctx.Flag("account"), TargetURL: ctx.Flag("target-url"), Selectors: selectors,
			SubmitSelector: ctx.Flag("submit-selector"), SuccessSelector: ctx.Flag("success-selector"),
			Allowed: allowed, DurationSeconds: positiveInt(ctx.Flag("duration-seconds"), 120),
			Exposure: "protected_browser",
		}
		return request(core, ctx.Flag("workspace"), http.MethodPost, "/credential-use/browser/sessions", payload)
	}
}

func act(core *cliapp.ScenarioApp) func(cliapp.OperationContext) (browserResult, error) {
	return func(ctx cliapp.OperationContext) (browserResult, error) {
		action := strings.TrimSpace(ctx.Flag("action"))
		switch action {
		case "fill", "clear", "submit", "confirm", "count-records":
		default:
			return browserResult{}, fmt.Errorf("--action must be one of fill, clear, submit, confirm, or count-records")
		}
		sessionID, err := sessionPath(ctx.Flag("session-id"))
		if err != nil {
			return browserResult{}, err
		}
		return request(core, ctx.Flag("workspace"), http.MethodPost, "/credential-use/browser/sessions/"+sessionID+"/actions", actionRequest{Action: action})
	}
}

func closeSession(core *cliapp.ScenarioApp) func(cliapp.OperationContext) (browserResult, error) {
	return func(ctx cliapp.OperationContext) (browserResult, error) {
		sessionID, err := sessionPath(ctx.Flag("session-id"))
		if err != nil {
			return browserResult{}, err
		}
		return request(core, ctx.Flag("workspace"), http.MethodPost, "/credential-use/browser/sessions/"+sessionID+"/close", nil)
	}
}

func sessionPath(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if _, err := uuid.Parse(id); err != nil {
		return "", fmt.Errorf("--session-id must be a valid protected browser session UUID")
	}
	return url.PathEscape(id), nil
}

func request(core *cliapp.ScenarioApp, workspace, method, path string, payload any) (browserResult, error) {
	var headers map[string]string
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		headers = map[string]string{"X-Workspace-ID": workspace}
	}
	body, err := core.RequestWithHeaders(method, path, nil, payload, headers)
	if err != nil {
		return browserResult{}, cliapp.WrapAPIError("protected browser session", err, nil)
	}
	var result browserResult
	if err := json.Unmarshal(body, &result); err != nil {
		return browserResult{}, fmt.Errorf("decode protected browser response: %w", err)
	}
	return result, nil
}

func report(_ cliapp.OperationContext, result browserResult) cliapp.MutationReport {
	operation := result.OperationClass
	if operation == "" {
		operation = "session_metadata"
	}
	status := result.Status
	if status == "" {
		status = "accepted"
	}
	resultLine := fmt.Sprintf("Protected browser operation %s (%s).", operation, status)
	if operation == "protected_record_count" && result.RecordCount != nil {
		resultLine = fmt.Sprintf("%d records.", *result.RecordCount)
	} else if strings.Contains(operation, "uncertain") {
		resultLine += " The receipt is uncertain; do not infer login success."
	} else if strings.Contains(operation, "matched") {
		resultLine += " The marker matched; this receipt is not independent authentication proof."
	}
	return cliapp.MutationReport{Result: []string{resultLine}}
}

func positiveInt(raw string, fallback int) int {
	var value int
	if _, err := fmt.Sscan(strings.TrimSpace(raw), &value); err != nil || value <= 0 {
		return fallback
	}
	return value
}

func parseSelectors(raw string) (map[string]string, error) {
	selectors := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &selectors); err != nil || len(selectors) == 0 {
		return nil, fmt.Errorf("--selectors must be a non-empty JSON object mapping username, password, or totp to CSS selectors")
	}
	for name, selector := range selectors {
		if name != "username" && name != "password" && name != "totp" {
			return nil, fmt.Errorf("unsupported protected field %q in --selectors", name)
		}
		if strings.TrimSpace(selector) == "" {
			return nil, fmt.Errorf("selector for %q must not be empty", name)
		}
	}
	return selectors, nil
}
