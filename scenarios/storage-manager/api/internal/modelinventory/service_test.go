package modelinventory

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	models "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	modelsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"

	"storage-manager/internal/census"
	"storage-manager/internal/providers"
)

type fakeRuntime struct {
	decision providers.ModelEvictionDecision
	policy   providers.ModelRetentionPolicy
}

func (r fakeRuntime) Last() providers.ModelEvictionDecision  { return r.decision }
func (r fakeRuntime) Policy() providers.ModelRetentionPolicy { return r.policy }

type imageStorageFixture struct {
	modelsconnect.UnimplementedModelsServiceHandler
	report *models.GetModelStorageResponse
	limit  atomic.Int32
}

func (h *imageStorageFixture) GetModelStorage(_ context.Context, req *connect.Request[models.GetModelStorageRequest]) (*connect.Response[models.GetModelStorageResponse], error) {
	h.limit.Store(req.Msg.GetReceiptLimit())
	return connect.NewResponse(h.report), nil
}

func TestOwnerReportRetainsPreviewsAndReceiptEvidence(t *testing.T) {
	dir := t.TempDir()
	owner := &imageStorageFixture{
		report: &models.GetModelStorageResponse{
			Report: &models.ModelStorageReport{
				Policy: &models.ModelStoragePolicy{AutoOffload: true, FloorBytes: 120 << 30}, SelectedBytes: 123,
				Candidates: []*models.ModelStorageCandidate{
					{ModelId: "image-governed", Selected: true, Bytes: 123, BytesBasis: "allocated"},
					{ModelId: "image-held", Protected: []string{"in_use"}},
				},
			},
			Receipts: []*models.ModelOffloadReceipt{
				{Id: "receipt-1", ModelId: "image-old", CreatedAt: "2026-11-26T13:56:01Z", Bytes: 300, Outcome: "removed"},
			},
		},
	}
	mux := http.NewServeMux()
	path, handler := modelsconnect.NewModelsServiceHandler(owner)
	mux.Handle(path, handler)
	mux.HandleFunc("GET /api/v1/models/containment", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("{\"env\":{\"managed_root\":" + strconv.Quote(dir) + ",\"cache_root\":" + strconv.Quote(filepath.Join(dir, "cache")) + "}}"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	r := imageToolsReader{client: server.Client(), resolve: func(context.Context, string) (string, error) {
		return server.URL, nil
	}}
	obs := r.observe(t.Context())
	require.NoError(t, obs.reportErr)
	require.NoError(t, obs.locationErr)
	require.Equal(t, int32(receiptLimit), owner.limit.Load())
	require.Equal(t, dir, obs.managedRoot)
	receipt, source := obs.receipts()
	require.Equal(t, "observed", source.Status)
	require.Len(t, receipt, 1)
	require.Equal(t, "image-old", receipt[0].Model)
	require.Equal(t, "receipt-1", receipt[0].ID)
	require.Equal(t, uint64(300), receipt[0].Bytes)
	image := obs.report()
	require.Contains(t, string(image.Report), `"selected_bytes":"123"`)
	require.Equal(t, Automatic, image.ModelVerdicts[0].Policy)
	require.Equal(t, Protected, image.ModelVerdicts[1].Policy)
	require.Equal(t, "in_use", image.ModelVerdicts[1].PolicyReason)
}

func TestRuntimeVerdictsUseConfiguredApprovalAndOwnerEvidence(t *testing.T) {
	now := time.Now()
	source := fakeRuntime{
		policy: providers.ModelRetentionPolicy{
			Approval: providers.ModelApprovalOperator, CheckInterval: time.Minute, IdleWindow: time.Hour,
			Stores: []providers.ModelStoreConfig{{Resource: "ollama"}, {Resource: "ollaya"}},
		},
		decision: providers.ModelEvictionDecision{
			ObservedAt: now,
			Stores:     []providers.ModelStoreSummary{{Resource: "ollama", ModelRoot: "/managed/ollama"}, {Resource: "ollaya", Error: "daemon unavailable"}},
			Candidates: []providers.ModelCandidate{
				{Resource: "ollama", Name: "candidate", Eligible: true, ReacquireExact: true},
				{Resource: "ollama", Name: "protected", Held: "loaded in memory"},
			},
		},
	}
	service := &Service{runtime: source}
	result, policies, _ := service.runtimeReport(now)
	require.Equal(t, "partial", result.Status)
	require.Equal(t, ApprovalRequired, policies["ollama"].policy)
	require.Equal(t, Unknown, policies["ollaya"].policy)
	require.Equal(t, int64(3600), result.Policy.IdleWindowSeconds)
	require.Equal(t, ApprovalRequired, result.ModelVerdicts[0].Policy)
	require.Equal(t, Protected, result.ModelVerdicts[1].Policy)
	require.Equal(t, "loaded in memory", result.ModelVerdicts[1].PolicyReason)

	source.policy.Approval = providers.ModelApprovalAutomatic
	service.runtime = source
	result, _, _ = service.runtimeReport(now)
	require.Equal(t, Unknown, result.ModelVerdicts[0].Policy)
	source.policy.Approval = providers.ModelApprovalReportOnly
	service.runtime = source
	result, _, _ = service.runtimeReport(now)
	require.Equal(t, AlarmOnly, result.ModelVerdicts[0].Policy)

	result, policies, _ = service.runtimeReport(now.Add(3 * time.Minute))
	require.Equal(t, "unknown", result.Status)
	require.NotNil(t, result.Decision)
	require.Empty(t, result.ModelVerdicts)
	require.Equal(t, Unknown, policies["ollama"].policy)
}

func TestInventoryReadCoalescesAndKeepsUnknownOwnerEvidence(t *testing.T) {
	root := t.TempDir()
	var loads atomic.Int32
	wait := make(chan struct{})
	svc := &Service{
		roots: rootRequest{repoRoot: root, getenv: func(string) string { return "" }},
		load: func() (storage.OwnerInventory, error) {
			loads.Add(1)
			<-wait
			return storage.OwnerInventory{}, errors.New("declarations unavailable")
		},
		imageTools: func(context.Context) imageObservation {
			return imageObservation{reportErr: errors.New("owner down"), locationErr: errors.New("owner locations unknown")}
		},
		receiptPath: func(string) (string, error) { return filepath.Join(root, "missing-receipts"), nil },
		now:         time.Now,
	}

	var started sync.WaitGroup
	var finished sync.WaitGroup
	for range 10 {
		started.Add(1)
		finished.Add(1)
		go func() {
			defer finished.Done()
			started.Done()
			report, err := svc.Read(t.Context())
			if err != nil {
				t.Error(err)
				return
			}
			if report.Coverage.Status != "partial" || report.ImageTools.Evidence != "owner down" || report.AllocatedBytes != nil {
				t.Errorf("unexpected observation %+v", report)
			}
		}()
	}
	started.Wait()
	close(wait)
	finished.Wait()
	require.Equal(t, int32(1), loads.Load())
}

func TestRecentRuntimeReceiptsAreBoundedAndKeepFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model-evictions.jsonl")
	record := `{"resource":"ollama","model":"example","at":"2026-11-26T13:50:01Z","unique_bytes":123,"status":"failed","error":"busy","operation_id":"operation"}`
	file, err := os.Create(path)
	require.NoError(t, err)
	for range receiptLimit + 5 {
		_, err = file.WriteString(record + "\n")
		require.NoError(t, err)
	}
	_, err = file.WriteString("{\"resource\":\"ollama\"")
	require.NoError(t, err)
	require.NoError(t, file.Close())
	rows, partial, err := readReceiptTail(path, "ollama")
	require.NoError(t, err)
	require.True(t, partial)
	require.Len(t, rows, receiptLimit)
	require.Equal(t, "failed", rows[0].Outcome)
	require.Equal(t, "busy", rows[0].Error)
	require.Equal(t, "operation", rows[0].ID)
	require.Equal(t, "owner_unique_file_estimate", rows[0].BytesBasis)
}

func TestCensusFindingsCarryObservedBytesAndMissingEvidence(t *testing.T) {
	observed := int64(8192)
	now := time.Now()
	service := &Service{
		now: func() time.Time { return now },
		last: &Report{
			ObservedAt: now,
			Coverage:   Coverage{Status: "partial", Evidence: []string{"Image Tools inventory unavailable"}},
			Findings: []Finding{
				{Code: "MODEL_RETENTION_UNCOVERED", Severity: "warning", Path: "/known/models", AllocatedBytes: &observed, Message: "No lifecycle owner observed."},
			},
		},
	}
	var snapshot census.Report
	service.AddToCensus(t.Context(), &snapshot)
	rows := snapshot.Findings
	require.Len(t, rows, 2)
	require.Equal(t, "MODEL_COVERAGE_INCOMPLETE", rows[0].Code)
	require.Contains(t, rows[0].Message, "Image Tools inventory unavailable")
	require.Equal(t, "MODEL_RETENTION_UNCOVERED", rows[1].Code)
	require.Equal(t, observed, *rows[1].ObservedBytes)
	require.Equal(t, "/known/models", rows[1].Path)
}

func TestDeclarationsRecognizeModelCachesAndCarryBudgets(t *testing.T) {
	root := t.TempDir()
	models := filepath.Join(root, "weights")
	owner := storage.OwnerManifest{
		Kind: storage.OwnerResource, ID: "fixture", ManifestPath: filepath.Join(root, "resources", "fixture", "resource.json"),
		StorageEntries: []storage.StorageEntry{
			{Name: "medium-model-cache", Path: storage.PortablePath{Value: models}, Budget: &storage.BudgetDeclaration{MaxBytes: "1GiB"}},
			{Name: "model_hub_cache", Path: storage.PortablePath{Value: filepath.Join(root, "hub")}},
			{Name: "database", Path: storage.PortablePath{Value: filepath.Join(root, "database")}},
			{Name: "models", Path: storage.PortablePath{Value: filepath.Join(root, "private")}, Sensitive: true},
		},
	}
	var report Report
	r := rootRequest{repoRoot: root}
	r.declaredRoots(storage.OwnerInventory{Owners: []storage.OwnerManifest{owner}}, &report, nil)
	require.Len(t, report.Roots, 2)
	require.Equal(t, "medium-model-cache", report.Roots[0].Entry)
	require.Equal(t, int64(1<<30), *report.Roots[0].BudgetBytes)
	require.Equal(t, models, report.Roots[0].Path)
	require.Equal(t, AlarmOnly, report.Roots[0].Policy)
	require.Equal(t, "model_hub_cache", report.Roots[1].Entry)
	require.Equal(t, Protected, report.Roots[1].Policy)
}
