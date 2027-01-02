package agentaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/cli-core/browserclient"
	"github.com/vrooli/cli-core/cliapp"
	sessionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/agentaccess"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/agentaccess/agentaccessv1connect"
	"google.golang.org/protobuf/encoding/protojson"

	"device-control/cli/browser/internal/appctx"
)

type sessionCommand func(*appctx.Context, string, cliapp.RunContext) error

func existing(ctx *appctx.Context, command sessionCommand) func(cliapp.RunContext) error {
	return func(rc cliapp.RunContext) error {
		id := strings.TrimSpace(rc.Flag("session"))
		if !browserinteraction.ValidSessionID(id) {
			return errors.New("choose a valid existing --session")
		}
		return command(ctx, id, rc)
	}
}

// A request file and individual fields are mutually exclusive. In particular
// a flag must never silently send a saved action to a different destination.
func readInput(rc cliapp.RunContext, input any, fields func() error) error {
	if !rc.FlagProvided("request-file") {
		return fields()
	}
	for _, option := range rc.FlagBindings() {
		if option.Provided && option.Name != "session" {
			return fmt.Errorf("choose --request-file or --%s", option.Name)
		}
	}
	return readStrictRequest("request-file", rc.Flag("request-file"), input)
}

func number(rc cliapp.RunContext, name string) (int, error) {
	if !rc.FlagProvided(name) {
		return 0, nil
	}
	n, err := strconv.ParseInt(rc.Flag(name), 10, 32)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("--%s requires a non-negative integer", name)
	}
	return int(n), nil
}

func open(ctx *appctx.Context, rc cliapp.RunContext) error {
	var input openInput
	err := readInput(rc, &input, func() error {
		input.Backend = rc.Flag("backend")
		input.StartURL = rc.Flag("start-url")
		input.ReuseMode = rc.Flag("reuse-mode")
		input.TabID = rc.Flag("tab-id")
		var err error
		if input.ViewportWidth, err = number(rc, "viewport-width"); err != nil {
			return err
		}
		input.ViewportHeight, err = number(rc, "viewport-height")
		return err
	})
	if err != nil {
		return err
	}
	wire := openWire{openInput: input, ConsentReceipt: strings.TrimSpace(os.Getenv(consentReceiptEnv))}
	return doJSON(ctx, "POST", "/browser/sessions", wire, rc.Stdout())
}

func attach(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var input attachInput
	if err := readInput(rc, &input, func() error { input.TabID = rc.Flag("tab-id"); return nil }); err != nil {
		return err
	}
	wire := attachWire{attachInput: input, ConsentReceipt: strings.TrimSpace(os.Getenv(consentReceiptEnv)), ApprovalReceipt: strings.TrimSpace(os.Getenv(approvalReceiptEnv))}
	return doTargetJSON(ctx, id, "attach", input, wire, browserclient.Output{JSON: rc.Stdout()})
}

func observe(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var input observeInput
	if err := readInput(rc, &input, func() error { input.PageID = rc.Flag("page-id"); return nil }); err != nil {
		return err
	}
	return doTargetJSON(ctx, id, "observe", input, input, browserclient.Output{JSON: rc.Stdout(), Screenshot: rc.Flag("out")})
}

// events follows the managed session's console and network events over SSE.
// The broker authorizes one observe admission before committing the stream;
// each data line is one bounded ObservationEvent printed as JSON.
func events(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	modalities := rc.FlagValues("modality")
	if len(modalities) == 0 {
		modalities = []string{"console", "network"}
	}
	query := url.Values{}
	for _, modality := range modalities {
		if trimmed := strings.TrimSpace(modality); trimmed != "" {
			query.Add("modality", trimmed)
		}
	}
	headers, err := brokerHeaders()
	if err != nil {
		return err
	}
	return streamBrowserEvents(ctx, id, query, headers, rc.Stdout())
}

func readSession(operation string) sessionCommand {
	return func(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
		return doJSON(ctx, "GET", sessionPath(id, operation), nil, rc.Stdout())
	}
}

func runTask(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var task browserinteraction.Task
	if err := readStrictRequest("request-file", rc.Flag("request-file"), &task); err != nil {
		return err
	}
	if err := task.Validate(); err != nil {
		return err
	}
	return doJSON(ctx, "POST", sessionPath(id, "task"), task, rc.Stdout())
}

func act(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var input actInput
	err := readInput(rc, &input, func() error {
		idx, err := number(rc, "instruction-index")
		if err != nil {
			return err
		}
		var action json.RawMessage
		if err := readStrictRequest("action-file", rc.Flag("action-file"), &action); err != nil {
			return err
		}
		input.TargetURL = rc.Flag("target-url")
		input.Instruction, err = json.Marshal(struct {
			Index  int             `json:"index"`
			Node   string          `json:"node_id,omitempty"`
			Action json.RawMessage `json:"action"`
		}{idx, rc.Flag("node-id"), action})
		return err
	})
	if err != nil {
		return err
	}
	if len(input.Instruction) == 0 {
		return errors.New("browser act request requires typed instruction")
	}
	wire := actWire{actInput: input, ApprovalReceipt: strings.TrimSpace(os.Getenv(approvalReceiptEnv))}
	return doTargetJSON(ctx, id, "act", input, wire, browserclient.Output{JSON: rc.Stdout()})
}

// sequence has a typed, ordered result for every attempted step. An RPC
// success can deliver a partial result, which must fail a CI invocation.
func sequence(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var items []json.RawMessage
	if err := readStrictRequest("instructions-file", rc.Flag("instructions-file"), &items); err != nil {
		return err
	}
	if len(items) == 0 || len(items) > 25 {
		return errors.New("supply 1 to 25 typed instructions")
	}
	msg := &sessionv1.RunTaskRequest{SessionId: id}
	for i, raw := range items {
		action := &sessionv1.RunTaskInstruction{}
		if protojson.Unmarshal(raw, action) != nil || action.Action == nil || action.ApprovalReceipt != "" {
			return fmt.Errorf("instruction %d needs a typed action without an approval receipt", i+1)
		}
		msg.Instructions = append(msg.Instructions, action)
	}
	headers, err := brokerHeaders()
	if err != nil {
		return err
	}
	req := connect.NewRequest(msg)
	for k, v := range headers {
		req.Header().Set(k, v)
	}
	client := agentaccessv1connect.NewBrowserSessionServiceClient(cliapp.NewRelativeConnectHTTPClient(ctx.Core), "")
	response, err := client.RunTask(context.Background(), req)
	if err != nil {
		return err
	}
	if err := cliapp.PrintProtoJSON(rc.Stdout(), response.Msg); err != nil {
		return err
	}
	if !response.Msg.Completed || len(response.Msg.Results) != len(msg.Instructions) {
		return errors.New("browser sequence stopped early. Inspect the trace before retrying")
	}
	return nil
}

func (input *draftTraceInput) fields(rc cliapp.RunContext) error {
	input.Name = rc.Flag("name")
	input.Description = rc.Flag("description")
	return readStrictRequest("assertions-file", rc.Flag("assertions-file"), &input.Assertions)
}

func (input draftTraceInput) validate() error {
	if strings.TrimSpace(input.Name) == "" || len(input.Assertions) == 0 {
		return errors.New("supply a name and at least one typed assertion")
	}
	return nil
}

func draftTrace(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var input draftTraceInput
	if err := readInput(rc, &input, func() error { return input.fields(rc) }); err != nil {
		return err
	}
	if err := input.validate(); err != nil {
		return err
	}
	return doJSON(ctx, "POST", sessionPath(id, "trace/draft"), input, rc.Stdout())
}

func promote(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var input promoteInput
	err := readInput(rc, &input, func() error {
		input.ProjectID = rc.Flag("project-id")
		return input.fields(rc)
	})
	if err != nil {
		return err
	}
	if err := input.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(input.ProjectID) != input.ProjectID {
		return errors.New("use an exact project ID")
	}
	return doJSON(ctx, "POST", sessionPath(id, "trace/promote"), input, rc.Stdout())
}

func replayFlow(ctx *appctx.Context, id string, rc cliapp.RunContext) error {
	var input struct {
		WorkflowID      string            `json:"workflow_id"`
		WorkflowVersion int               `json:"workflow_version"`
		Parameters      map[string]string `json:"parameters,omitempty"`
	}
	err := readInput(rc, &input, func() error {
		input.WorkflowID = rc.Flag("workflow-id")
		version, err := number(rc, "workflow-version")
		if err != nil {
			return err
		}
		input.WorkflowVersion = version
		if path := rc.Flag("parameters-file"); path != "" {
			return readStrictRequest("parameters-file", path, &input.Parameters)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !safePathSegment(input.WorkflowID) || input.WorkflowVersion <= 0 {
		return errors.New("browser replay-flow requires a safe workflow ID and positive workflow version")
	}
	body := struct {
		Version    int               `json:"workflow_version"`
		Parameters map[string]string `json:"parameters,omitempty"`
	}{input.WorkflowVersion, input.Parameters}
	return doJSON(ctx, "POST", sessionPath(id, "workflows/"+input.WorkflowID+"/replay"), body, rc.Stdout())
}
