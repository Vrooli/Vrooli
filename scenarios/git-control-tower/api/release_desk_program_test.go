package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"connectrpc.com/connect"
	"git-control-tower/internal/releasedesk"
	library "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library"
	"github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library/library_v1connect"
	programs "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	"google.golang.org/protobuf/proto"
)

func TestReleaseProgramPinMatchesReviewedContract(t *testing.T) {
	base := "../.vrooli/program-runtime/release-text."
	declaration, err := os.ReadFile(base + "json")
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(base + "py")
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	h.Write(declaration)
	h.Write([]byte{0})
	h.Write(source)
	if got := hex.EncodeToString(h.Sum(nil)); got != releaseTextDigest {
		t.Fatalf("Review the release program's source, binding and budgets before updating its execution pin to %s", got)
	}
}

type recordingReleaseLibrary struct {
	library_v1connect.LibraryServiceClient
	record     *programs.Program
	admissions int
	version    uint32
	last       *library.RunDeclaredProgramRequest
}

func (r *recordingReleaseLibrary) GetDeclaredExecution(_ context.Context, _ *connect.Request[library.GetDeclaredExecutionRequest]) (*connect.Response[library.GetDeclaredExecutionResponse], error) {
	return connect.NewResponse(&library.GetDeclaredExecutionResponse{Found: r.record != nil, Program: r.record, AdmissionContractVersion: r.version}), nil
}
func (r *recordingReleaseLibrary) RunDeclaredProgram(_ context.Context, req *connect.Request[library.RunDeclaredProgramRequest]) (*connect.Response[library.RunDeclaredProgramResponse], error) {
	if r.last != nil {
		if !proto.Equal(r.last, req.Msg) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("key reused with changed intent"))
		}
		return connect.NewResponse(&library.RunDeclaredProgramResponse{Program: r.record}), nil
	}
	r.admissions++
	r.last = req.Msg
	r.record = &programs.Program{Id: "prog-sample", ProgramName: releaseTextProgram, ProgramDigest: req.Msg.ExpectedDigest, Status: programs.ProgramStatus_PROGRAM_STATUS_RUNNING}
	return connect.NewResponse(&library.RunDeclaredProgramResponse{Program: r.record}), nil
}

func TestReleaseProgramAdoptsExactAdmissionAndRefusesOldRuntime(t *testing.T) {
	r := &recordingReleaseLibrary{version: 2}
	p := &releaseProgramProvider{releaseDeskAgent: &releaseDeskAgent{}, client: func(context.Context) (library_v1connect.LibraryServiceClient, error) { return r, nil }}
	ctx := stagedAgentOwnerContext()
	pin, err := p.Prepare(ctx, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	task := releasedesk.Task{Program: pin, Kind: "area", Tier: "fast", Packet: json.RawMessage(`{"area":"fixture"}`)}
	first, err := p.Start(ctx, task, "test-key")
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := p.Start(ctx, task, "test-key")
	if err != nil || first != replayed || r.admissions != 1 {
		t.Fatalf("replayed=%+v admissions=%d err=%v", replayed, r.admissions, err)
	}
	if r.last.GetExpectedDigest() != releaseTextDigest || r.last.GetAdmissionDeadline() != pin.Deadline || !r.last.GetAsync() || len(r.last.GetGrants()) != 0 {
		t.Fatalf("unexpected admission: %+v", r.last)
	}
	if _, err = p.Get(ctx, "unrelated-id", task); err == nil {
		t.Fatal("foreign handle was accepted")
	}
	original := task
	task.Packet = json.RawMessage(`{"area":"unrelated"}`)
	if _, err = p.Start(ctx, task, "test-key"); err == nil || r.admissions != 1 {
		t.Fatal("different input adopted an unrelated execution")
	}
	task = original
	r.version, r.record = 1, nil
	if _, err = p.Start(ctx, task, "test-key"); err == nil || r.admissions != 1 {
		t.Fatal("dispatched to runtime without atomic keyed execution")
	}
	if _, err = p.Start(context.Background(), task, "test-key"); err == nil {
		t.Fatal("background caller was able to dispatch")
	}
}

func TestReleaseProgramKeepsMeasuredTokensWhenChargeUnknown(t *testing.T) {
	pin := &releasedesk.ProgramAdmission{Digest: "pin"}
	p := &programs.Program{Id: "p", ProgramName: releaseTextProgram, ProgramDigest: "pin", Status: programs.ProgramStatus_PROGRAM_STATUS_SUCCEEDED, Stdout: `{"program":"git-control-tower.release-text","status":"ok","signals":{"text":"<gct_release_area/>","providerCallsMade":1,"usage":{"inputTokens":"356","outputTokens":"40","inputTokensProvenance":"USAGE_PROVENANCE_PROVIDER_REPORTED","outputTokensProvenance":"USAGE_PROVENANCE_PROVIDER_REPORTED","costProvenance":"USAGE_PROVENANCE_UNKNOWN"}}}`}
	ex, err := projectReleaseProgram(p, pin, "p")
	if err != nil || !ex.TokensKnown || ex.TokensUsed != 396 || ex.ChargeKnown {
		t.Fatalf("usage=%+v err=%v", ex, err)
	}
}

func (r *recordingReleaseLibrary) CloseDeclaredAdmission(_ context.Context, req *connect.Request[library.RunDeclaredProgramRequest]) (*connect.Response[library.RunDeclaredProgramResponse], error) {
	if r.record == nil {
		r.last = req.Msg
		r.record = &programs.Program{Id: "closed", ProgramName: releaseTextProgram, ProgramDigest: req.Msg.ExpectedDigest, Status: programs.ProgramStatus_PROGRAM_STATUS_CANCELLED}
	}
	return connect.NewResponse(&library.RunDeclaredProgramResponse{Program: r.record}), nil
}

func TestReleaseProgramCancellationClosesMissingAdmissionAndDrainsAcceptedCall(t *testing.T) {
	r := &recordingReleaseLibrary{version: 2}
	p := &releaseProgramProvider{releaseDeskAgent: &releaseDeskAgent{}, client: func(context.Context) (library_v1connect.LibraryServiceClient, error) { return r, nil }}
	ctx := stagedAgentOwnerContext()
	pin, err := p.Prepare(ctx, "cancellation")
	if err != nil {
		t.Fatal(err)
	}
	task := releasedesk.Task{Program: pin, Kind: "area", Tier: "fast", Packet: json.RawMessage(`{"area":"fixture"}`)}
	closed, err := p.Close(ctx, task, "cancellation")
	if err != nil || r.admissions != 0 || closed.Status != "cancelled" {
		t.Fatalf("close=%+v admissions=%d err=%v", closed, r.admissions, err)
	}
	replay, err := p.Start(ctx, task, "cancellation")
	if err != nil || replay.Status != "cancelled" || r.admissions != 0 {
		t.Fatalf("late replay after closure launched work: %+v, %v", replay, err)
	}
	r.record, r.last = nil, nil
	started, err := p.Start(ctx, task, "cancellation")
	if err != nil {
		t.Fatal(err)
	}
	draining, err := p.Cancel(ctx, started.ID, task)
	if err != nil || draining.Status != "running" || r.admissions != 1 {
		t.Fatalf("draining=%+v admissions=%d err=%v", draining, r.admissions, err)
	}
}
