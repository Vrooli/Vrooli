package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/internal/releasedesk"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	inference "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	library "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library"
	"github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library/library_v1connect"
	programs "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

const releaseTextProgram = "git-control-tower.release-text"

// Pin the reviewed executable, including its only declared binding. A changed
// working-tree program cannot silently widen an existing GCT deployment.
const releaseTextDigest = "63ac34335ce958381f30eb3542a2ac0322960341df66ed69ab678603e7fa574e"

// Historical (even unacknowledged) AM admissions keep their original owner.
// Each new job carries its pinned local-only program admission in GCT's
// existing review job row. Program Runtime owns deduplication and execution.
type releaseProgramProvider struct {
	*releaseDeskAgent
	client func(context.Context) (library_v1connect.LibraryServiceClient, error)
}

func newReleaseProgramProvider(legacy *releaseDeskAgent) *releaseProgramProvider {
	httpClient := &http.Client{Timeout: 15 * time.Second, Transport: provenance.ForwardingTransport{Base: http.DefaultTransport}}
	return &releaseProgramProvider{releaseDeskAgent: legacy, client: func(ctx context.Context) (library_v1connect.LibraryServiceClient, error) {
		base, err := discovery.ResolveScenarioURLDefault(ctx, "program-runtime")
		if err != nil {
			return nil, err
		}
		return library_v1connect.NewLibraryServiceClient(httpClient, base), nil
	}}
}

func releaseProgramKey(key string) string {
	digest := sha256.Sum256([]byte(key))
	return "gct-release-" + hex.EncodeToString(digest[:])
}

func (p *releaseProgramProvider) Prepare(ctx context.Context, key string) (*releasedesk.ProgramAdmission, error) {
	if !p.CanStart(ctx) {
		return nil, errors.New("release text admission requires verified caller credentials")
	}
	return &releasedesk.ProgramAdmission{
		Key: releaseProgramKey(key), Digest: releaseTextDigest,
		Deadline:   time.Now().UTC().Add(23 * time.Hour).Format(time.RFC3339Nano),
		AgentRunID: provenance.FromContext(ctx).RunID,
	}, nil
}

func (p *releaseProgramProvider) Start(ctx context.Context, task releasedesk.Task, key string) (releasedesk.Execution, error) {
	if task.Program == nil {
		return p.releaseDeskAgent.Start(ctx, task, key)
	}
	return p.admit(ctx, task, key, false)
}

func (p *releaseProgramProvider) Close(ctx context.Context, task releasedesk.Task, key string) (releasedesk.Execution, error) {
	return p.admit(ctx, task, key, true)
}

func (p *releaseProgramProvider) admit(ctx context.Context, task releasedesk.Task, key string, closeAdmission bool) (releasedesk.Execution, error) {
	pin := task.Program
	if pin == nil || pin.Key != releaseProgramKey(key) || len(task.Packet) > releasedesk.MaxPacketBytes || !json.Valid(task.Packet) || pin.Digest == "" {
		return releasedesk.Execution{}, releasedesk.PermanentError{Err: errors.New("invalid release text program admission")}
	}
	if !p.CanStart(ctx) || pin.AgentRunID != provenance.FromContext(ctx).RunID {
		return releasedesk.Execution{}, errors.New("release text admission requires the originating caller's credentials")
	}
	client, err := p.client(ctx)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	// Verify keyed admission before sending any work. Older runtimes can
	// ignore new protobuf fields, so a successful unkeyed call is unsafe.
	prior, err := client.GetDeclaredExecution(ctx, stagedMessageRequest(ctx, &library.GetDeclaredExecutionRequest{Name: releaseTextProgram, IdempotencyKey: pin.Key}))
	if err != nil {
		return releasedesk.Execution{}, err
	}
	if prior.Msg.GetAdmissionContractVersion() < 2 {
		return releasedesk.Execution{}, releasedesk.PermanentError{Err: errors.New("Program Runtime does not support atomic release admission")}
	}
	// Submission/replay also verifies all inputs and the original provenance.
	// A keyed read alone verifies the name and key but not the packet.
	values, err := structpb.NewStruct(map[string]any{"kind": task.Kind, "tier": task.Tier, "packet": string(task.Packet)})
	if err != nil {
		return releasedesk.Execution{}, err
	}
	origin := programs.Provenance_PROVENANCE_OPERATOR
	if pin.AgentRunID != "" {
		origin = programs.Provenance_PROVENANCE_AGENT
	}
	msg := &library.RunDeclaredProgramRequest{Name: releaseTextProgram, ExpectedDigest: pin.Digest, IdempotencyKey: pin.Key, AdmissionDeadline: pin.Deadline, Inputs: values, Async: true, Provenance: origin}
	var response *connect.Response[library.RunDeclaredProgramResponse]
	if closeAdmission {
		response, err = client.CloseDeclaredAdmission(ctx, stagedMessageRequest(ctx, msg))
	} else {
		response, err = client.RunDeclaredProgram(ctx, stagedMessageRequest(ctx, msg))
	}
	if err != nil {
		// A transport failure leaves admission uncertain. Replaying the same
		// pinned request lets the owner distinguish it from changed intent.
		if connect.CodeOf(err) == connect.CodeInvalidArgument || connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return releasedesk.Execution{}, releasedesk.PermanentError{Err: err}
		}
		return releasedesk.Execution{}, err
	}
	return projectReleaseProgram(response.Msg.GetProgram(), pin, "")
}

func (p *releaseProgramProvider) Get(ctx context.Context, id string, task releasedesk.Task) (releasedesk.Execution, error) {
	if task.Program == nil {
		return p.releaseDeskAgent.Get(ctx, id, task)
	}
	client, err := p.client(ctx)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	response, err := client.GetDeclaredExecution(ctx, stagedMessageRequest(ctx, &library.GetDeclaredExecutionRequest{Name: releaseTextProgram, IdempotencyKey: task.Program.Key}))
	if err != nil {
		return releasedesk.Execution{}, err
	}
	return projectReleaseProgram(response.Msg.GetProgram(), task.Program, id)
}

func (p *releaseProgramProvider) Cancel(ctx context.Context, id string, task releasedesk.Task) (releasedesk.Execution, error) {
	if task.Program == nil {
		return p.releaseDeskAgent.Cancel(ctx, id, task)
	}
	// A program that won admission drains its bounded inference call. The
	// job remains cancelling until the authoritative terminal observation.
	return p.Get(ctx, id, task)
}

func projectReleaseProgram(program *programs.Program, pin *releasedesk.ProgramAdmission, id string) (releasedesk.Execution, error) {
	if program.GetProgramName() != releaseTextProgram || program.GetProgramDigest() != pin.Digest || program.GetId() == "" || (id != "" && program.GetId() != id) {
		return releasedesk.Execution{}, errors.New("release text program returned a different execution identity")
	}
	out := releasedesk.Execution{ID: program.GetId(), WallTimeMillis: program.GetWallTimeMillis(), TokensUsed: program.GetUsageTokens(), TokensKnown: program.GetUsageAccountingComplete(), ChargeMicroUSD: program.GetUsageChargeMicros(), ChargeKnown: program.GetUsageChargeMeasured()}
	switch program.GetStatus() {
	case programs.ProgramStatus_PROGRAM_STATUS_ACCEPTED, programs.ProgramStatus_PROGRAM_STATUS_RUNNING:
		out.Status = "running"
	case programs.ProgramStatus_PROGRAM_STATUS_CANCELLED:
		out.Status = "cancelled"
	case programs.ProgramStatus_PROGRAM_STATUS_FAILED:
		out.Status, out.ErrorCode, out.Error = "failed", program.GetFailureCause().String(), program.GetFailureDetail()
	case programs.ProgramStatus_PROGRAM_STATUS_SUCCEEDED:
		var envelope struct {
			Program string `json:"program"`
			Status  string `json:"status"`
			Signals struct {
				Text  string          `json:"text"`
				Usage json.RawMessage `json:"usage"`
				Calls int             `json:"providerCallsMade"`
			} `json:"signals"`
			Errors []struct {
				Class  string `json:"class"`
				Detail string `json:"detail"`
			} `json:"errors"`
		}
		out.Status, out.ErrorCode, out.Error = "failed", "release_inference_failed", "release text program returned no validated text"
		if len(program.GetStdout()) <= 128<<10 && json.Unmarshal([]byte(program.GetStdout()), &envelope) == nil && envelope.Program == releaseTextProgram {
			if envelope.Signals.Calls == 1 && len(envelope.Signals.Usage) != 0 {
				// Program Runtime combines token and charge completeness. The
				// gateway can measure both token counts without knowing a price.
				var usage inference.Usage
				measured := inference.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED
				if protojson.Unmarshal(envelope.Signals.Usage, &usage) == nil &&
					usage.GetInputTokensProvenance() == measured && usage.GetOutputTokensProvenance() == measured &&
					usage.InputTokens >= 0 && usage.OutputTokens >= 0 && usage.InputTokens <= math.MaxInt64-usage.OutputTokens {
					out.TokensUsed, out.TokensKnown = usage.InputTokens+usage.OutputTokens, true
				}
			}
			if envelope.Status == "ok" && envelope.Signals.Text != "" {
				out.Status, out.Text, out.Error, out.ErrorCode = "succeeded", envelope.Signals.Text, "", ""
			} else if len(envelope.Errors) > 0 {
				out.Error = strings.TrimSpace(envelope.Errors[0].Class + " " + envelope.Errors[0].Detail)
			}
		}
	default:
		return releasedesk.Execution{}, fmt.Errorf("unknown release program status %s", program.GetStatus())
	}
	return out, nil
}
