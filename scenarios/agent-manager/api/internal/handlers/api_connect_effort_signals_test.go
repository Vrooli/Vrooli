package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/supervision"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	eventpb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type measurementRunOwner struct{ run *domain.Run }

func (m measurementRunOwner) GetRun(_ context.Context, id uuid.UUID) (*domain.Run, error) {
	if m.run == nil || m.run.ID != id {
		return nil, errors.New("run not found")
	}
	return m.run, nil
}
func (measurementRunOwner) ContinueRun(context.Context, uuid.UUID, string, string) error { return nil }
func (measurementRunOwner) StopRun(context.Context, uuid.UUID) error                     { return nil }
func (measurementRunOwner) ParkRun(context.Context, uuid.UUID, string, *time.Time) error { return nil }
func (measurementRunOwner) WakeRun(context.Context, uuid.UUID, string) error             { return nil }

func TestRecordEffortSignalRPCValidatesAndRejectsDerivedKinds(t *testing.T) {
	ctx := context.Background()
	db, err := sqlx.Connect("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := coredb.EnsureSchemas(ctx, db, coredb.SchemaProviderFunc(supervision.Schema)); err != nil {
		t.Fatal(err)
	}
	repo := supervision.NewRepository(db)
	efforts := supervision.NewEffortService(repo, nil, supervision.EffortDiscoveryConfig{Root: t.TempDir()})
	h := NewAgentManagerConnectHandler(nil, &supervision.Service{Efforts: efforts})
	path, rpc := apiconnect.NewAgentManagerServiceHandler(h)
	mux := http.NewServeMux()
	mux.Handle(path, rpc)
	principalSubject := "run-test"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := identity.Principal{Kind: identity.ActorAgent, Subject: principalSubject, Verified: true}
		AgentOperationMiddleware(mux).ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	}))
	defer server.Close()
	client := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL, connect.WithProtoJSON())

	if _, err := client.RecordEffortSignal(ctx, connect.NewRequest(&pb.RecordEffortSignalRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty request code = %v, err = %v", connect.CodeOf(err), err)
	}
	_, err = client.RecordEffortSignal(ctx, connect.NewRequest(&pb.RecordEffortSignalRequest{EffortRef: "effort:test", Kind: supervision.SignalOperatorAnswer}))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("derived signal was accepted: code=%v err=%v", connect.CodeOf(err), err)
	}
	_, err = client.RecordEffortSignal(ctx, connect.NewRequest(&pb.RecordEffortSignalRequest{EffortRef: "effort:test", Kind: supervision.SignalMeasurement, RunId: principalSubject, Measurement: &pb.ResearchMeasurement{TopicId: "bad"}}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid measurement code=%v err=%v", connect.CodeOf(err), err)
	}
}

func TestRecordEffortMeasurementRPCPersistsReplaysAndProjectsTypedBoard(t *testing.T) {
	ctx := context.Background()
	db, err := sqlx.Connect("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := coredb.EnsureSchemas(ctx, db, coredb.SchemaProviderFunc(supervision.Schema)); err != nil {
		t.Fatal(err)
	}
	repo := supervision.NewRepository(db)
	runID := uuid.MustParse("60b571e2-876c-4574-8744-5423f75e285e")
	effortRef := "effort:eo1-rpc-fixture"
	projectRoot := t.TempDir()
	run := &domain.Run{ID: runID, Status: domain.RunStatusRunning, WorkReferences: []*eventpb.WorkReference{{Kind: "effort", Id: effortRef, Verified: true, Visibility: eventpb.WorkReferenceVisibility_WORK_REFERENCE_VISIBILITY_PUBLIC, State: eventpb.WorkReferenceState_WORK_REFERENCE_STATE_ACTIVE, Relationship: "orchestrator"}}}
	efforts := supervision.NewEffortService(repo, measurementRunOwner{run: run}, supervision.EffortDiscoveryConfig{Root: t.TempDir(), ProjectRoot: projectRoot})
	enrollment := &pb.EffortEnrollment{EffortRef: effortRef, DestinationRef: "path:fixture/GOAL.md", Subjects: []*pb.EffortSubject{{Owner: "agent-manager", Kind: "run", Reference: runID.String(), RunId: runID.String(), Role: "orchestrator"}}}
	if _, err := efforts.Enroll(ctx, &pb.EnrollEffortRequest{Enrollment: enrollment, IdempotencyKey: "test-enrollment"}, supervision.EffortActor{ID: "test-operator", Operator: true}); err != nil {
		t.Fatal(err)
	}
	h := NewAgentManagerConnectHandler(nil, &supervision.Service{Efforts: efforts})
	path, rpc := apiconnect.NewAgentManagerServiceHandler(h)
	mux := http.NewServeMux()
	mux.Handle(path, rpc)
	principalSubject := runID.String()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := identity.Principal{Kind: identity.ActorAgent, Subject: principalSubject, Verified: true}
		AgentOperationMiddleware(mux).ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	}))
	defer server.Close()
	client := apiconnect.NewAgentManagerServiceClient(server.Client(), server.URL, connect.WithProtoJSON())
	measurement := &pb.ResearchMeasurement{TopicId: "experiment-operations", WorkstreamIds: []string{"EO1"}, DimensionId: "computed-measures", Value: 1, Unit: "dimensions", TargetOp: ">=", TargetValue: 436, ObservedAt: timestamppb.New(time.Date(2026, 12, 22, 1, 30, 0, 0, time.UTC)), ProducerId: "research-desk.measurement-producer", ProducerRevision: "v1", SourceLocator: "/home/matthalloran8/.vrooli/research/topics", SourceSha256: "a9114bd22cda1f7db09a8c61c24d7b1db5cdd0f90d0917e7de1cf2a66922f127", IdempotencyKey: "eo1-rpc-fixture:reading-1"}
	request := &pb.RecordEffortSignalRequest{EffortRef: effortRef, Kind: supervision.SignalMeasurement, RunId: runID.String(), Measurement: measurement}
	first, err := client.RecordEffortSignal(ctx, connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	if first.Msg.GetMeasurement() == nil || first.Msg.GetMeasurement().GetDimensionId() != measurement.DimensionId || !first.Msg.GetNewlyRecorded() {
		t.Fatalf("typed first response: %+v", first.Msg)
	}
	replay, err := client.RecordEffortSignal(ctx, connect.NewRequest(request))
	if err != nil {
		t.Fatal(err)
	}
	if replay.Msg.GetSeq() != first.Msg.GetSeq() || replay.Msg.GetNewlyRecorded() {
		t.Fatalf("replay was not idempotent: first=%+v replay=%+v", first.Msg, replay.Msg)
	}
	principalSubject = uuid.NewString()
	if _, err := client.RecordEffortSignal(ctx, connect.NewRequest(request)); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("caller run attributed a different run: code=%v err=%v", connect.CodeOf(err), err)
	}
	principalSubject = runID.String()
	stored, latest, err := repo.ListEffortSignals(ctx, effortRef, 0, 20)
	if err != nil || latest != 1 || len(stored) != 1 || stored[0].GetMeasurement().GetSourceSha256() != measurement.SourceSha256 {
		t.Fatalf("stored typed signal: latest=%d signals=%+v err=%v", latest, stored, err)
	}
	board, err := client.GetEffortBoard(ctx, connect.NewRequest(&pb.GetEffortBoardRequest{EffortRef: effortRef}))
	if err != nil {
		t.Fatal(err)
	}
	rows := board.Msg.GetRows()
	if len(rows) != 1 {
		t.Fatalf("board rows=%d", len(rows))
	}
	dims := rows[0].GetGoalHome().GetResearchDimensions()
	if len(dims) != 1 || dims[0].GetTopicId() != measurement.TopicId || dims[0].GetDimensionId() != measurement.DimensionId || dims[0].GetCurrent() != 1 || dims[0].GetTarget() != 436 || dims[0].GetUnit() != "dimensions" || dims[0].GetSourceSha256() != measurement.SourceSha256 {
		t.Fatalf("typed board projection missing: %+v", dims)
	}
}
