package harnesscontract

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// TransportInput is the caller's concrete inputs for one control invocation.
// Values carries extension inputs for a future operation without changing the
// planner signature.
type TransportInput struct {
	SessionID   string
	RequestID   string
	Text        string
	Model       string
	Agent       string
	Title       string
	Decision    string
	MessageID   string
	Key         string
	ServerName  string
	Config      string
	FormID      string
	InboxID     string
	Answer      string
	Variables   string
	Skill       string
	Resume      string
	Action      string
	Resources   string
	Save        string
	Idle        string
	Directory   string
	Command     string
	Name        string
	Description string
	Files       string
	Server      string
	Binary      string
	Values      map[string]string
}

// TransportPlan is the exact command a supported control would execute, or the
// reason it cannot be executed. A dry run prints this; execute passes Command to
// the process runner.
type TransportPlan struct {
	Supported bool              `json:"supported"`
	Adapter   string            `json:"adapter,omitempty"`
	Operation string            `json:"operation"`
	Event     string            `json:"event,omitempty"`
	Method    string            `json:"method,omitempty"`
	Path      string            `json:"path,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
	Body      map[string]any    `json:"body,omitempty"`
	Command   []string          `json:"command,omitempty"`
	Pending   bool              `json:"pending,omitempty"`
	Reason    string            `json:"reason,omitempty"`
}

// PlanTransport resolves one control into an executable adapter command. The
// planner is pure: it never runs a process, so a dry run and a test exercise the
// exact same plan that execution uses.
func (c *Contract) PlanTransport(operationID, event string, input TransportInput) (TransportPlan, error) {
	operation, ok := c.Operation(strings.TrimSpace(operationID))
	if !ok {
		return TransportPlan{}, fmt.Errorf("unknown operation %q", operationID)
	}
	binding := operation.Transport
	plan := TransportPlan{Operation: operation.ID, Adapter: c.Transport.Adapter}
	if !binding.Supported {
		plan.Reason = binding.Reason
		return plan, fmt.Errorf("operation %q is not supported by this harness: %s", operation.ID, binding.Reason)
	}
	resolvedEvent, err := resolveTransportEvent(operation, event)
	if err != nil {
		return plan, err
	}
	plan.Supported = true
	plan.Event = resolvedEvent
	plan.Method = strings.ToUpper(binding.Method)

	values := transportValues(binding, resolvedEvent, input)
	params, err := resolveTransportParams(operation.ID, binding, values)
	if err != nil {
		return plan, err
	}
	body, err := resolveBodyFields(operation.ID, binding.Body, binding.OptionalBody, values)
	if err != nil {
		return plan, err
	}
	command, path, err := c.buildTransportCommand(plan.Method, binding.Path, binding.Params, params, body, binding.HasBody, input)
	if err != nil {
		return plan, err
	}
	plan.Params, plan.Body, plan.Path, plan.Command = params, body, path, command
	return plan, nil
}

func resolveTransportEvent(operation Operation, event string) (string, error) {
	event = strings.TrimSpace(event)
	if event == "" {
		if len(operation.Events) != 1 {
			return "", fmt.Errorf("operation %q has multiple outcomes; choose one of: %s", operation.ID, strings.Join(operation.Events, ", "))
		}
		return operation.Events[0], nil
	}
	if !containsFold(operation.Events, event) {
		return "", fmt.Errorf("operation %q offers events %s, not %q", operation.ID, strings.Join(operation.Events, ", "), event)
	}
	return event, nil
}

func transportValues(binding TransportBinding, event string, input TransportInput) map[string]string {
	values := map[string]string{
		"session":     input.SessionID,
		"sessionID":   input.SessionID,
		"requestID":   input.RequestID,
		"text":        input.Text,
		"model":       input.Model,
		"agent":       input.Agent,
		"title":       input.Title,
		"decision":    input.Decision,
		"messageID":   input.MessageID,
		"key":         input.Key,
		"server":      input.ServerName,
		"config":      input.Config,
		"formID":      input.FormID,
		"inboxID":     input.InboxID,
		"answer":      input.Answer,
		"variables":   input.Variables,
		"skill":       input.Skill,
		"resume":      input.Resume,
		"action":      input.Action,
		"resources":   input.Resources,
		"save":        input.Save,
		"idle":        input.Idle,
		"directory":   input.Directory,
		"command":     input.Command,
		"name":        input.Name,
		"description": input.Description,
		"files":       input.Files,
	}
	for key, value := range input.Values {
		if _, exists := values[key]; !exists || strings.TrimSpace(values[key]) == "" {
			values[key] = value
		}
	}
	for key, value := range binding.EventInputs[event] {
		if strings.TrimSpace(values[key]) == "" {
			values[key] = value
		}
	}
	return values
}

func resolveTransportParams(operationID string, binding TransportBinding, values map[string]string) (map[string]string, error) {
	params := map[string]string{}
	for _, param := range binding.Params {
		value := strings.TrimSpace(values[param])
		if value == "" {
			return nil, fmt.Errorf("operation %q requires --%s", operationID, param)
		}
		params[param] = value
	}
	return params, nil
}

func resolveBodyFields(operationID string, fields map[string]TransportField, optionalFields []string, values map[string]string) (map[string]any, error) {
	body := map[string]any{}
	optional := map[string]bool{}
	for _, field := range optionalFields {
		optional[field] = true
	}
	for field, source := range fields {
		raw := strings.TrimSpace(values[source.From])
		if raw == "" {
			if optional[field] {
				continue
			}
			return nil, fmt.Errorf("operation %q body field %q requires input %q", operationID, field, source.From)
		}
		switch source.Type {
		case "string":
			body[field] = raw
		case "bool":
			value, err := strconv.ParseBool(raw)
			if err != nil {
				return nil, fmt.Errorf("operation %q field %q expects a boolean, got %q", operationID, field, raw)
			}
			body[field] = value
		case "json":
			var value any
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				return nil, fmt.Errorf("operation %q field %q expects JSON: %w", operationID, field, err)
			}
			body[field] = value
		case "csv":
			values := []string{}
			for _, part := range strings.Split(raw, ",") {
				if part = strings.TrimSpace(part); part != "" {
					values = append(values, part)
				}
			}
			body[field] = values
		case "model_ref":
			ref, err := parseModelRef(raw)
			if err != nil {
				return nil, err
			}
			body[field] = ref
		default:
			return nil, fmt.Errorf("operation %q body field %q has unknown type %q", operationID, field, source.Type)
		}
	}
	return body, nil
}

func (c *Contract) buildTransportCommand(method, pathTemplate string, pathParams []string, params map[string]string, body map[string]any, hasBody bool, input TransportInput) ([]string, string, error) {
	command := append([]string(nil), c.Transport.Command...)
	if len(command) == 0 {
		return nil, "", fmt.Errorf("contract transport command is empty")
	}
	if binary := strings.TrimSpace(input.Binary); binary != "" {
		command[0] = binary
	}
	// opencode api takes the resolved path, not a path template plus --param:
	// --param is for query parameters. Resolve here so the dry run is the exact
	// command execution uses.
	path := pathTemplate
	for _, param := range pathParams {
		path = strings.ReplaceAll(path, "{"+param+"}", url.PathEscape(params[param]))
	}
	command = append(command, method, path)
	if hasBody || len(body) > 0 {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, "", fmt.Errorf("encode request body: %w", err)
		}
		command = append(command, "--data", string(data))
	}
	if server := strings.TrimSpace(input.Server); server != "" {
		command = append(command, "--server", server)
	}
	return command, path, nil
}

// PlanCreateSession builds the optional first step of a control that starts a
// new session before sending its main request.
func (c *Contract) PlanCreateSession(operationID string, input TransportInput) (TransportPlan, error) {
	operation, ok := c.Operation(strings.TrimSpace(operationID))
	if !ok {
		return TransportPlan{}, fmt.Errorf("unknown operation %q", operationID)
	}
	binding := operation.Transport
	plan := TransportPlan{Operation: operation.ID, Adapter: c.Transport.Adapter}
	if !binding.Supported || !binding.CreateSession {
		return plan, fmt.Errorf("operation %q does not create a session", operation.ID)
	}
	values := transportValues(binding, "", input)
	body, err := resolveBodyFields(operation.ID, binding.CreateBody, binding.CreateOptionalBody, values)
	if err != nil {
		return plan, err
	}
	command, path, err := c.buildTransportCommand("POST", binding.CreatePath, nil, nil, body, true, input)
	if err != nil {
		return plan, err
	}
	plan.Supported, plan.Method, plan.Path, plan.Body, plan.Command = true, "POST", path, body, command
	return plan, nil
}

// parseModelRef turns a provider/id identity into the API's Model.Ref. The
// first slash separates the provider from a model id that may itself contain
// slashes (for example openrouter/deepseek/deepseek-v4.1-flash).
func parseModelRef(value string) (map[string]string, error) {
	provider, id, found := strings.Cut(strings.TrimSpace(value), "/")
	if !found || strings.TrimSpace(provider) == "" || strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("expected provider/model, got %q", value)
	}
	return map[string]string{"providerID": strings.TrimSpace(provider), "id": strings.TrimSpace(id)}, nil
}
