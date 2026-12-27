package neighbours

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"connectrpc.com/connect"
	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Agents gives work to coding agents through the app that manages them.
type Agents struct {
	App
	// Profile names the way of working for a person's own jobs, and Defaults is that
	// way, for an app that does not know it yet.
	Profile  string
	Defaults func() (*domainv1.AgentProfile, error)
}

const actor = "vrooli-onboarding"

func (a Agents) open(ctx context.Context) (apiconnect.AgentManagerServiceClient, error) {
	base, err := a.base(ctx)
	if err != nil {
		return nil, err
	}
	return apiconnect.NewAgentManagerServiceClient(a.client(), base, connect.WithProtoJSON()), nil
}

func (a Agents) profile(ctx context.Context, client apiconnect.AgentManagerServiceClient, key string) (*domainv1.AgentProfile, error) {
	answer, err := client.ListProfiles(ctx, connect.NewRequest(&apiv1.ListProfilesRequest{Limit: proto.Int32(5000)}))
	if err != nil {
		return nil, err
	}
	for _, profile := range answer.Msg.GetProfiles() {
		if profile.GetProfileKey() == key {
			return profile, nil
		}
	}
	return nil, fmt.Errorf("%w: it does not know %s yet", ErrSilent, key)
}

// Role returns which way of working a profile uses.
func (a Agents) Role(ctx context.Context, key string) (string, error) {
	client, err := a.open(ctx)
	if err != nil {
		return "", err
	}
	profile, err := a.profile(ctx, client, key)
	return profile.GetRoleRef(), err
}

// ReadProfile reads a way of working from the file its owner keeps.
func ReadProfile(path string) (*domainv1.AgentProfile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	profile := &domainv1.AgentProfile{}
	return profile, protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(data, profile)
}

// Ready says whether work can be given. It wakes nothing.
func (a Agents) Ready(ctx context.Context) error {
	if a.resting(ctx) {
		return nil
	}
	a.Wake = nil
	client, err := a.open(ctx)
	if err != nil {
		return err
	}
	_, err = client.Health(ctx, connect.NewRequest(&apiv1.HealthRequest{}))
	return err
}

func (a Agents) Start(ctx context.Context, task firstjob.Task) (string, error) {
	client, err := a.open(ctx)
	if err != nil {
		return "", err
	}
	way, err := a.Defaults()
	if err != nil {
		return "", err
	}
	made, err := client.CreateTask(ctx, connect.NewRequest(&apiv1.CreateTaskRequest{Task: &domainv1.Task{
		Title: task.Title, Description: task.Prompt, ScopePath: task.Folder, ProjectRoot: task.Folder, CreatedBy: actor,
	}}))
	if err != nil {
		return "", refused(err)
	}
	request := &apiv1.CreateRunRequest{
		TaskId: made.Msg.GetTask().GetId(), ProfileRef: &apiv1.ProfileRef{ProfileKey: a.Profile, Defaults: way}, Tag: proto.String("first-job-" + task.Key),
		RunMode: domainv1.RunMode_RUN_MODE_SANDBOXED.Enum(), IdempotencyKey: proto.String("first-job-" + task.Key), Prompt: proto.String(task.Prompt),
	}
	if task.Role != "" {
		request.InlineConfig = &domainv1.RunConfigOverrides{RoleRef: proto.String(task.Role)}
	}
	answer, err := client.CreateRun(ctx, connect.NewRequest(request))
	if err != nil {
		return "", refused(err)
	}
	return answer.Msg.GetRun().GetId(), nil
}

// kinds are the names agents give to what they do.
var kinds = map[string]firstjob.Kind{
	"read": firstjob.Reads, "read_file": firstjob.Reads, "view": firstjob.Reads,
	"edit": firstjob.Writes, "write": firstjob.Writes, "multiedit": firstjob.Writes, "apply_patch": firstjob.Writes, "file_change": firstjob.Writes, "patch": firstjob.Writes,
	"bash": firstjob.Runs, "shell": firstjob.Runs, "command_execution": firstjob.Runs, "exec_command": firstjob.Runs, "exec": firstjob.Runs,
}

func (a Agents) Progress(ctx context.Context, id string, after int64) (firstjob.Progress, error) {
	client, err := a.open(ctx)
	if err != nil {
		return firstjob.Progress{}, err
	}
	answer, err := client.GetRun(ctx, connect.NewRequest(&apiv1.GetRunRequest{RunId: id}))
	if err != nil {
		return firstjob.Progress{}, err
	}
	run := answer.Msg.GetRun()
	now := firstjob.Progress{Copy: run.GetSandboxId(), Next: after, Why: run.GetErrorMsg()}
	switch run.GetStatus() {
	case domainv1.RunStatus_RUN_STATUS_NEEDS_REVIEW, domainv1.RunStatus_RUN_STATUS_COMPLETE:
		now.Ended = true
	case domainv1.RunStatus_RUN_STATUS_FAILED, domainv1.RunStatus_RUN_STATUS_CANCELLED:
		now.Ended, now.Failed = true, true
	}
	for more := true; more; {
		page, err := client.GetRunEvents(ctx, connect.NewRequest(&apiv1.GetRunEventsRequest{RunId: id, AfterSequence: proto.Int64(now.Next), Limit: proto.Int32(500)}))
		if err != nil {
			return now, err
		}
		for _, event := range page.Msg.GetEvents() {
			now.Next = max(now.Next, event.GetSequence())
			now.Acts = append(now.Acts, acts(event)...)
		}
		more = page.Msg.GetHasMore() && len(page.Msg.GetEvents()) > 0
	}
	return now, nil
}

func acts(event *domainv1.RunEvent) []firstjob.Act {
	call := event.GetToolCall()
	kind, known := kinds[strings.ToLower(call.GetToolName())]
	if !known {
		return nil
	}
	var list []firstjob.Act
	input := call.GetInput().AsMap()
	add := func(subject any) {
		if text, ok := subject.(string); ok && text != "" {
			list = append(list, firstjob.Act{Kind: kind, Subject: text, At: event.GetTimestamp().AsTime()})
		}
	}
	names := []string{"file_path", "filePath", "path"}
	if kind == firstjob.Runs {
		names = []string{"command", "cmd"}
	}
	for _, name := range names {
		add(input[name])
	}
	if changes, ok := input["changes"].([]any); ok {
		for _, change := range changes {
			if one, ok := change.(map[string]any); ok {
				add(one["path"])
			}
		}
	}
	return list
}

func (a Agents) Files(ctx context.Context, id string) ([]firstjob.File, error) {
	client, err := a.open(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := client.GetRunDiff(ctx, connect.NewRequest(&apiv1.GetRunDiffRequest{RunId: id}))
	if err != nil {
		return nil, err
	}
	var files []firstjob.File
	for _, file := range answer.Msg.GetDiff().GetFiles() {
		files = append(files, firstjob.File{Path: file.GetPath(), Added: int(file.GetAdditions()), Removed: int(file.GetDeletions()), Diff: file.GetPatch()})
	}
	return files, nil
}

func (a Agents) Keep(ctx context.Context, id string) error {
	client, err := a.open(ctx)
	if err != nil {
		return err
	}
	answer, err := client.ApproveRun(ctx, connect.NewRequest(&apiv1.ApproveRunRequest{RunId: id, Actor: proto.String(actor)}))
	if err != nil {
		return refused(err)
	}
	if result := answer.Msg.GetResult(); !result.GetSuccess() {
		return errors.New("the changes were not saved: " + result.GetMessage())
	}
	return nil
}

func (a Agents) Discard(ctx context.Context, id string) error {
	client, err := a.open(ctx)
	if err != nil {
		return err
	}
	_, err = client.RejectRun(ctx, connect.NewRequest(&apiv1.RejectRunRequest{RunId: id, Actor: proto.String(actor), Reason: "The person did not keep it."}))
	return refused(err)
}

// refused tells apart that the app wants the answer from the person itself.
func refused(err error) error {
	if code := connect.CodeOf(err); err != nil && (code == connect.CodeUnauthenticated || code == connect.CodePermissionDenied) {
		return errors.Join(firstjob.ErrAskThere, err)
	}
	return err
}

// Decided says what the person answered in the app itself.
func (a Agents) Decided(ctx context.Context, id string) (firstjob.Decision, error) {
	a.Wake = nil
	client, err := a.open(ctx)
	if err != nil {
		return firstjob.Undecided, err
	}
	answer, err := client.GetRun(ctx, connect.NewRequest(&apiv1.GetRunRequest{RunId: id}))
	if err != nil {
		return firstjob.Undecided, err
	}
	switch answer.Msg.GetRun().GetApprovalState() {
	case domainv1.ApprovalState_APPROVAL_STATE_APPROVED:
		return firstjob.SaidYes, nil
	case domainv1.ApprovalState_APPROVAL_STATE_REJECTED:
		return firstjob.SaidNo, nil
	}
	return firstjob.Undecided, nil
}

func (a Agents) Stop(ctx context.Context, id string) error {
	client, err := a.open(ctx)
	if err != nil {
		return err
	}
	_, err = client.StopRun(ctx, connect.NewRequest(&apiv1.StopRunRequest{RunId: id}))
	return err
}

var _ firstjob.Agents = Agents{}

// noLimit is for calls that take as long as a person's own tests.
func noLimit(client *http.Client) *http.Client {
	patient := *client
	patient.Timeout = 0
	return &patient
}
