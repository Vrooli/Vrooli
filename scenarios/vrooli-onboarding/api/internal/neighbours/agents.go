package neighbours

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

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
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if a.resting(ctx) {
		return nil
	}
	a.Wake = nil
	client, err := a.open(ctx)
	if err != nil {
		return err
	}
	answer, err := client.Health(ctx, connect.NewRequest(&apiv1.HealthRequest{}))
	if err == nil && !answer.Msg.GetReadiness() {
		return errors.New("the coding agent service is not ready")
	}
	return err
}

// Register creates the task without dispatching a coding agent.
func (a Agents) Register(ctx context.Context, task firstjob.Task) (string, error) {
	if task.Key == "" || task.Role == "" {
		return "", errors.New("choose a coding agent before creating a task")
	}
	client, err := a.open(ctx)
	if err != nil {
		return "", err
	}
	made, err := client.CreateTask(ctx, connect.NewRequest(&apiv1.CreateTaskRequest{Task: &domainv1.Task{
		Title: task.Title, Description: task.Prompt, ScopePath: task.Folder, ProjectRoot: task.Folder, CreatedBy: actor,
	}}))
	if err != nil {
		return "", refused(err)
	}
	return made.Msg.GetTask().GetId(), nil
}

func (a Agents) Start(ctx context.Context, task firstjob.Task) (string, error) {
	if task.Role == "" || task.ID == "" || task.Key == "" {
		return "", errors.New("choose a coding agent before starting work")
	}
	client, err := a.open(ctx)
	if err != nil {
		return "", err
	}
	way, err := a.Defaults()
	if err != nil {
		return "", err
	}
	// A profile can already exist in the other app and differ from our
	// defaults. Require a protected, reviewed copy on this run as well.
	box := way.GetSandboxConfig()
	if box.GetMode() != domainv1.SandboxMode_SANDBOX_MODE_PROTECTED || !box.GetManualReview() ||
		box.AutoApply == nil || box.GetAutoApply() || box.ApplyOnFailure == nil || box.GetApplyOnFailure() {
		return "", errors.New("the first job needs a protected copy with manual review")
	}
	request := &apiv1.CreateRunRequest{
		TaskId: task.ID, ProfileRef: &apiv1.ProfileRef{ProfileKey: a.Profile, Defaults: way}, Tag: proto.String("first-job-" + task.Key),
		RunMode: domainv1.RunMode_RUN_MODE_SANDBOXED.Enum(), IdempotencyKey: proto.String("first-job-" + task.Key), Prompt: proto.String(task.Prompt),
		InlineConfig: &domainv1.RunConfigOverrides{RoleRef: proto.String(task.Role), SandboxConfig: box},
	}
	answer, err := client.CreateRun(ctx, connect.NewRequest(request))
	var run *domainv1.Run
	if err == nil {
		run = answer.Msg.GetRun()
	} else {
		// Losing the reply need not mean losing a paid run. Check only
		// after a transport failure and never retry an authority refusal.
		switch connect.CodeOf(err) {
		case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeUnknown:
			found, lookupErr := client.GetRunByTag(ctx, connect.NewRequest(&apiv1.GetRunByTagRequest{Tag: request.GetTag()}))
			if lookupErr != nil {
				return "", err
			}
			run = found.Msg.GetRun()
		default:
			return "", refused(err)
		}
	}
	if run.GetId() == "" || run.GetTaskId() != task.ID || run.GetIdempotencyKey() != request.GetIdempotencyKey() || run.GetRunMode() != request.GetRunMode() {
		return "", errors.New("the coding agent service did not confirm this run on a copy")
	}
	return run.GetId(), nil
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
	if run.GetId() != id {
		return firstjob.Progress{}, errors.New("the coding agent service answered for a different run")
	}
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
		prior := now.Next
		for _, event := range page.Msg.GetEvents() {
			now.Next = max(now.Next, event.GetSequence())
			now.Acts = append(now.Acts, acts(event)...)
		}
		more = page.Msg.GetHasMore()
		if more && now.Next == prior {
			return now, errors.New("the coding agent service repeated the same work page")
		}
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

func (a Agents) Review(ctx context.Context, id string) (firstjob.Review, error) {
	client, err := a.open(ctx)
	if err != nil {
		return firstjob.Review{}, err
	}
	answer, err := client.GetRunDiff(ctx, connect.NewRequest(&apiv1.GetRunDiffRequest{RunId: id}))
	if err != nil {
		return firstjob.Review{}, err
	}
	diff := answer.Msg.GetDiff()
	if diff.GetRunId() != id || !diff.GetFileCountVerified() {
		return firstjob.Review{}, errors.New("the coding agent service could not verify the full list of changes")
	}
	content := diff.GetContent()
	seen := make(map[string]bool)
	var files []firstjob.File
	for _, file := range diff.GetFiles() {
		if file.GetPath() == "" || seen[file.GetPath()] || file.GetPatch() == "" || file.GetIsBinary() {
			return firstjob.Review{}, errors.New("a changed file cannot be reviewed here")
		}
		seen[file.GetPath()] = true
		files = append(files, firstjob.File{Path: file.GetPath(), Added: int(file.GetAdditions()), Removed: int(file.GetDeletions()), Diff: file.GetPatch()})
	}
	if !coversPatch(content, files) {
		return firstjob.Review{}, errors.New("the file previews do not show the complete patch")
	}
	slices.SortFunc(files, func(a, b firstjob.File) int { return cmp.Compare(a.Path, b.Path) })
	// Hash the original bytes, never the sorted or rendered file summaries.
	return firstjob.Review{Files: files, PatchSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}, nil
}

// coversPatch checks that the previews account for the complete unified
// diff, in any order. Agent Manager separates file sections at the newline
// before each next header. Do not trim or normalize any other bytes.
func coversPatch(content string, files []firstjob.File) bool {
	sections := make(map[string]string, len(files))
	for _, file := range files {
		header, _, _ := strings.Cut(file.Diff, "\n")
		if header == "" || sections[header] != "" {
			return false
		}
		sections[header] = file.Diff
	}
	for len(sections) > 0 {
		header, _, _ := strings.Cut(content, "\n")
		patch, ok := sections[header]
		if !ok {
			return false
		}
		delete(sections, header)
		content, ok = strings.CutPrefix(content, patch)
		if !ok {
			return false
		}
		if len(sections) > 0 {
			content, ok = strings.CutPrefix(content, "\n")
			if !ok {
				return false
			}
		}
	}
	return content == ""
}

func validReview(expected string) bool {
	digest, err := hex.DecodeString(expected)
	return err == nil && len(digest) == sha256.Size && strings.ToLower(expected) == expected
}

func reviewError(err error) error {
	if connect.CodeOf(err) == connect.CodeUnimplemented {
		return firstjob.ErrReviewUnavailable
	}
	return refused(err)
}

func (a Agents) Keep(ctx context.Context, id, expectedPatchSHA256 string) error {
	if !validReview(expectedPatchSHA256) {
		return firstjob.ErrReviewUnavailable
	}
	client, err := a.open(ctx)
	if err != nil {
		return err
	}
	answer, err := client.ApproveReviewedRun(ctx, connect.NewRequest(&apiv1.ApproveReviewedRunRequest{RunId: id, Actor: proto.String(actor), ExpectedPatchSha256: expectedPatchSHA256}))
	if err != nil {
		return reviewError(err)
	}
	if result := answer.Msg.GetResult(); !result.GetSuccess() || result.GetIsPartial() || result.GetRemaining() != 0 {
		return errors.New("the changes were not saved: " + result.GetMessage())
	}
	return nil
}

func (a Agents) Discard(ctx context.Context, id, expectedPatchSHA256 string) error {
	if !validReview(expectedPatchSHA256) {
		return firstjob.ErrReviewUnavailable
	}
	client, err := a.open(ctx)
	if err != nil {
		return err
	}
	answer, err := client.RejectReviewedRun(ctx, connect.NewRequest(&apiv1.RejectReviewedRunRequest{RunId: id, Actor: proto.String(actor), ExpectedPatchSha256: expectedPatchSHA256, Reason: "The person did not keep it."}))
	if err == nil && answer.Msg.GetStatus() != "rejected" {
		return errors.New("the coding agent service did not confirm rejection")
	}
	return reviewError(err)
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
	if answer.Msg.GetRun().GetId() != id {
		return firstjob.Undecided, errors.New("the approval belongs to a different run")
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
	answer, err := client.StopRun(ctx, connect.NewRequest(&apiv1.StopRunRequest{RunId: id}))
	if err == nil && (answer.Msg.GetStatus() != "stopped" || answer.Msg.GetRun().GetId() != id) {
		return errors.New("the coding agent service did not confirm the stop")
	}
	return err
}

var _ firstjob.Agents = Agents{}

// noLimit is for calls that take as long as a person's own tests.
func noLimit(client *http.Client) *http.Client {
	patient := *client
	patient.Timeout = 0
	return &patient
}
