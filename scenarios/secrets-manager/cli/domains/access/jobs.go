package access

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"strings"

	"secrets-manager/cli/internal/support"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliapp"
)

type place struct {
	ItemID    string `json:"item_id"`
	Operation string `json:"operation"`
}

type job struct {
	ID        string   `json:"id"`
	Status    string   `json:"status"`
	GrantIDs  []string `json:"grant_ids,omitempty"`
	ExpiresAt string   `json:"expires_at"`
}

func runJob(core *cliapp.ScenarioApp, args []string, command string) error {
	fs := support.NewFlagSet("access " + command)
	workspace := fs.String("workspace", "", "workspace bound to the agent run")
	var opts jobOptions
	opts.bindFlags(fs, command)
	jsonFlag, format := support.JSONFlags(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected job arguments")
	}
	jsonOutput, err := support.ResolveJSONOutput(*jsonFlag, *format)
	if err != nil {
		return err
	}
	headers := map[string]string{}
	if value := strings.TrimSpace(*workspace); value != "" {
		headers["X-Workspace-ID"] = value
	}
	path, payload, err := opts.request(command, headers)
	if err != nil {
		return err
	}
	body, err := core.RequestWithHeaders(http.MethodPost, path, nil, payload, headers)
	if err != nil {
		return cliapp.WrapAPIError("access request", err, nil)
	}
	return printJob(command, body, jsonOutput)
}

type jobOptions struct {
	id, report                           string
	kind, key, reason, places            string
	replaces, refused                    string
	origin, username, sensitive, session string
	proposal                             map[string]*string
	seconds                              int
}

func (o *jobOptions) bindFlags(fs *flag.FlagSet, command string) {
	switch command {
	case "finish":
		fs.StringVar(&o.id, "id", "", "approved job id")
		fs.StringVar(&o.report, "report", "", "what the worker reports doing")
	case "wait":
		fs.StringVar(&o.id, "id", "", "request id")
		fs.IntVar(&o.seconds, "timeout-seconds", 20, "wait up to this many seconds")
	case "ask":
		o.proposal = make(map[string]*string)
		fs.StringVar(&o.session, "session-id", "", "protected browser session for a human handoff")
		for _, name := range []string{"amount", "currency", "purpose", "counterparty", "reference"} {
			o.proposal[name] = fs.String(name, "", "exact "+name+" of the money proposal")
		}
		fs.StringVar(&o.kind, "kind", "", "job, tonight, scope_change, hands, odd, money, missing_login, or new_account")
		fs.StringVar(&o.origin, "origin", "", "HTTPS service origin")
		fs.StringVar(&o.username, "username", "", "account name for the login")
		fs.StringVar(&o.sensitive, "sensitive-action", "", "send, delete, change_password, or money")
		fs.StringVar(&o.refused, "refused-id", "", "previously denied request to review")
		fs.StringVar(&o.replaces, "replaces-id", "", "replace this earlier job and end its granted access")
		fs.StringVar(&o.places, "places", "", "ordered JSON list of item_id and operation pairs")
		fs.StringVar(&o.reason, "reason", "", "why this job needs access")
		fs.StringVar(&o.key, "idempotency-key", "", "stable key for retries of the same job")
		fs.IntVar(&o.seconds, "duration-seconds", 3600, "job lifetime, up to 86400 seconds")
	}
}

func (o jobOptions) request(command string, headers map[string]string) (string, any, error) {
	const path = "/access-requests"
	if command == "ask" {
		body, err := o.ask()
		if o.key != "" {
			headers["Idempotency-Key"] = o.key
		}
		return path, body, err
	}
	parsed, err := uuid.Parse(o.id)
	if err != nil || parsed == uuid.Nil {
		return "", nil, fmt.Errorf("--id must be a request UUID")
	}
	endpoint := path + "/" + parsed.String() + "/" + command
	if command == "finish" {
		return endpoint, map[string]string{"report": o.report}, nil
	}
	if o.seconds < 1 || o.seconds > 600 {
		return "", nil, fmt.Errorf("--timeout-seconds must be between 1 and 600")
	}
	return endpoint, map[string]int{"timeout_seconds": o.seconds}, nil
}

func (o jobOptions) ask() (map[string]any, error) {
	entries, err := parsePlaces(o.places, o.kind)
	if err != nil {
		return nil, err
	}
	if o.seconds < 1 || o.seconds > 86400 {
		return nil, fmt.Errorf("--duration-seconds must be between 1 and 86400")
	}
	if o.session != "" && o.kind != "hands" {
		return nil, fmt.Errorf("--session-id requires --kind hands")
	}
	if err := o.validateProposal(); err != nil {
		return nil, err
	}
	body := map[string]any{
		"session_id": o.session, "kind": o.kind, "origin": o.origin, "username": o.username,
		"sensitive_action": o.sensitive, "refused_id": o.refused, "replaces_id": o.replaces,
		"places": entries, "reason": o.reason, "duration_seconds": o.seconds,
	}
	if o.kind == "money" {
		body["proposal"] = o.proposal
	}
	return body, nil
}

func (o jobOptions) validateProposal() error {
	for _, v := range o.proposal {
		if o.kind == "money" && *v == "" {
			return fmt.Errorf("money requires --amount, --currency, --purpose, --counterparty and --reference")
		}
		if o.kind != "money" && *v != "" {
			return fmt.Errorf("proposal fields require --kind money")
		}
	}
	return nil
}

func parsePlaces(places, kind string) ([]place, error) {
	if places == "" {
		switch kind {
		case "", "job", "scope_change", "tonight":
		default:
			return nil, nil
		}
	}
	var entries []place
	if err := json.Unmarshal([]byte(places), &entries); err != nil || len(entries) < 1 || len(entries) > 32 {
		return nil, fmt.Errorf("--places must be a JSON array of 1 to 32 places")
	}
	for _, entry := range entries {
		if strings.TrimSpace(entry.ItemID) == "" || strings.TrimSpace(entry.Operation) == "" {
			return nil, fmt.Errorf("each place needs item_id and operation")
		}
	}
	return entries, nil
}

func printJob(command string, body []byte, jsonOutput bool) error {
	var err error
	var result job
	if command == "wait" {
		var response struct {
			Request job `json:"request"`
		}
		err = json.Unmarshal(body, &response)
		result = response.Request
	} else {
		err = json.Unmarshal(body, &result)
	}
	if err != nil || result.ID == "" || result.Status == "" {
		return fmt.Errorf("invalid access request response")
	}
	lines := []string{fmt.Sprintf("Request %s is %s.", result.ID, result.Status)}
	for i, grant := range result.GrantIDs {
		lines = append(lines, fmt.Sprintf("Place %d grant %s", i+1, grant))
	}
	var next []string
	if result.Status == "pending" || result.Status == "owner_turn" {
		next = []string{support.CLIName + " access wait --id " + result.ID}
	}
	return support.PrintOperational(jsonOutput, json.RawMessage(body), cliapp.OperationalReport{Status: lines, NextSteps: next})
}
