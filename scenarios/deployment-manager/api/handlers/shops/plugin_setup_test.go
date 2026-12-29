package shops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"deployment-manager/deployments"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/evidence"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/testutil"
	"deployment-manager/profiles"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPluginDraftApproval(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	db := testutil.OpenSQLite(t)
	db.SetMaxOpenConns(1)
	require.NoError(t, modules.Initialize(ctx, db))
	repo := profiles.NewSQLRepository(db)
	_, err := repo.Create(ctx, &profiles.Profile{ID: "p", Scenario: "vega", Name: "Vega", Tiers: []int{2}, Settings: map[string]any{"other": "keep", "shops": map[string]any{"linux": map[string]any{"other": "keep"}}}})
	require.NoError(t, err)
	c := pluginProfile()
	archive := []byte("test archive")
	c.SHA = fmt.Sprintf("%x", sha256.Sum256(archive))
	calls := atomic.Int32{}
	mismatch := atomic.Bool{}
	blocked := atomic.Bool{}
	unsigned := atomic.Bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("download") == c.PackageID && r.URL.Query().Get("sha256") == c.SHA {
			if mismatch.Load() {
				_, _ = w.Write([]byte("changed archive"))
				return
			}
			_, _ = w.Write(archive)
			return
		}
		calls.Add(1)
		if r.URL.RequestURI() != "/api/v1/preparation/vega?profile=p" {
			t.Error(r.URL)
			http.NotFound(w, r)
			return
		}
		status := pluginPreparation{Scenario: "vega", Coordinate: c.Coordinate, Eligible: true, ServiceClient: true, Version: c.Version, ManagerConfigured: true, ProfileConfigured: true, ProvenanceConfigured: true, SigningConfigured: true, ScannerConfigured: true}
		if r.Method == "POST" {
			var q pluginOperation
			if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
				t.Error(err)
			}
			qualified := q.Action == "qualify"
			status.Candidate = &pluginDraft{ID: c.PackageID, Revision: c.SourceRevision, Version: c.Version, Digest: "sha256:" + c.SHA, CheckedAt: time.Now(), Conformant: true, Rehearsed: true, SourceVerified: qualified && !unsigned.Load(), Attested: qualified, Reported: qualified}
			if blocked.Load() {
				status.Blocker = "PLG-ATTEST-SCAN"
			}
			if mismatch.Load() {
				status.Candidate.ID = "1111111111111111"
			}
		}
		_ = json.NewEncoder(w).Encode(status)
	}))
	defer server.Close()
	router := mux.NewRouter()
	var offline atomic.Bool
	a := Destination{Profiles: repo, Resolve: func(context.Context, string) (string, error) {
		if offline.Load() {
			return "", fmt.Errorf("private detail")
		}
		return server.URL, nil
	}}
	(&Handler{Adapters: map[string]ramp.ShopAdapter{"dir": a}}).RegisterRoutes(router)
	user := identity.Principal{Subject: "owner", Kind: identity.ActorHuman, Verified: true, Scopes: []string{authz.ReadCapability, authz.WriteCapability}}
	call := func(q *pluginOperation, want int) pluginPreparation {
		t.Helper()
		method := "GET"
		if q != nil {
			method = "POST"
		}
		data, _ := json.Marshal(q)
		w := httptest.NewRecorder()
		request := httptest.NewRequest(method, "/api/v1/shops/dir/preparation?app=vega&profile=p", bytes.NewReader(data))
		router.ServeHTTP(w, request.WithContext(identity.WithPrincipal(ctx, user)))
		require.Equal(t, want, w.Code, w.Body.String())
		var out pluginPreparation
		if want == 200 {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		}
		return out
	}
	offline.Store(true)
	call(nil, http.StatusServiceUnavailable)
	offline.Store(false)
	ready := call(nil, 200)
	require.Equal(t, 1, ready.ProfileVersion)
	q := pluginOperation{Action: "compose", Revision: c.SourceRevision, Expected: 1}
	draft := call(&q, 200)
	require.False(t, draft.Linked)
	require.True(t, draft.Candidate.Rehearsed)
	require.Equal(t, 2, draft.ProfileVersion)
	call(&q, 409)
	require.Equal(t, int32(2), calls.Load(), "stale request reached packager")
	q = pluginOperation{Action: "qualify", Expected: 2, PackageID: c.PackageID, Revision: c.SourceRevision, Digest: "sha256:" + c.SHA, Coordinate: c.Coordinate}
	download := func(id string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/v1/shops/dir/preparation?app=vega&profile=p&download="+id+"&sha256="+c.SHA, nil)
		router.ServeHTTP(w, req.WithContext(identity.WithPrincipal(ctx, user)))
		require.Equal(t, want, w.Code, w.Body.String())
		if want == 200 {
			require.Equal(t, archive, w.Body.Bytes())
			require.Equal(t, "attachment; filename=plugin-"+id+".tar.gz", w.Header().Get("Content-Disposition"))
			require.Equal(t, "application/gzip", w.Header().Get("Content-Type"))
			require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			require.Contains(t, w.Header().Get("Content-Security-Policy"), "sandbox")
			require.Equal(t, c.SHA, w.Header().Get("X-Vrooli-Artifact-SHA256"))
		} else {
			require.NotContains(t, w.Body.String(), "changed archive")
		}
	}
	download("another-build", 409)
	download(c.PackageID, 200)
	mismatch.Store(true)
	download(c.PackageID, 502)
	call(&q, 502)
	mismatch.Store(false)
	blocked.Store(true)
	call(&q, 502)
	blocked.Store(false)
	unsigned.Store(true)
	call(&q, 502)
	unsigned.Store(false)
	user.Scopes = []string{authz.ReadCapability}
	call(&q, 403)
	user.Scopes = append(user.Scopes, authz.WriteCapability)
	out := call(&q, 200)
	require.True(t, out.Linked)
	reload := call(nil, 200)
	require.Equal(t, 3, reload.ProfileVersion)
	require.True(t, reload.Linked)
	require.True(t, reload.Candidate.Reported)
	current, err := repo.Get(ctx, "p")
	require.NoError(t, err)
	require.Equal(t, "keep", current.Settings.(map[string]any)["other"])
	require.Contains(t, current.Settings.(map[string]any)["shops"], "linux")
	ledger := evidence.NewSQLRepository(db, "sqlite")
	gates := deployments.NewSQLApprovalsRepository(db).WithEvidenceRepository(ledger)
	gate, err := gates.CheckReleaseGate(ctx, "p", c.SourceRevision)
	require.NoError(t, err)
	require.False(t, gate.Ready)
	require.Equal(t, "target_evidence_missing", gate.Reason)
	require.NoError(t, ledger.Save(ctx, "p", c.SourceRevision, &common.TargetVerdict{
		Target:      &common.EvidenceTarget{Ramp: "scenario-to-plugin", Os: "linux", Platform: "tool", DeviceKind: common.DeviceKind_DEVICE_KIND_HOST},
		Disposition: common.Disposition_DISPOSITION_PASSED, RunId: c.PackageID, EvidenceClass: "protocol", Refs: []*common.EvidenceRef{{Producer: "scenario-to-plugin", Kind: "agent-plugin-artifact", ArtifactId: c.PackageID, Checksum: "sha256:" + c.SHA, CreatedAt: timestamppb.Now()}},
	}))
	require.NoError(t, gates.Create(ctx, &deployments.DeploymentApproval{ID: "decision", ProfileID: "p", Platform: "tool", GitCommitHash: c.SourceRevision, ValidationID: c.PackageID, Status: "pending", CreatedAt: time.Now()}))
	gate, err = gates.CheckReleaseGate(ctx, "p", c.SourceRevision)
	require.NoError(t, err)
	require.False(t, gate.Ready)
	require.Equal(t, "approval_missing", gate.Reason)
	require.NoError(t, gates.UpdateDecision(ctx, "decision", "approved", "owner", ""))
	gate, err = gates.CheckReleaseGate(ctx, "p", c.SourceRevision)
	require.NoError(t, err)
	require.True(t, gate.Ready, "%+v", gate)
	require.Equal(t, c.PackageID, gate.Targets[0].EvidenceRunID)
	require.ErrorIs(t, gates.UpdateDecision(ctx, "decision", "rejected", "second-tab", ""), deployments.ErrApprovalChanged)
	// A rebuild of the same revision has to earn its own approval.
	verdicts, err := ledger.List(ctx, "p", c.SourceRevision, 1)
	require.NoError(t, err)
	require.Len(t, verdicts, 1)
	verdicts[0].RunId = "1111111111111111"
	verdicts[0].Refs[0].ArtifactId = verdicts[0].RunId
	require.NoError(t, ledger.Save(ctx, "p", c.SourceRevision, verdicts[0]))
	gate, err = gates.CheckReleaseGate(ctx, "p", c.SourceRevision)
	require.NoError(t, err)
	require.False(t, gate.Ready)
	require.Equal(t, "stale", gate.Targets[0].ApprovalStatus)
	// Failed inserts cannot invalidate another commit's pending approval.
	next := &deployments.DeploymentApproval{ID: "second", ProfileID: "p", Platform: "tool", GitCommitHash: "next", Status: "pending", CreatedAt: time.Now()}
	require.NoError(t, gates.Create(ctx, next))
	require.Error(t, gates.Create(ctx, &deployments.DeploymentApproval{ID: "duplicate", ProfileID: "p", Platform: "tool", GitCommitHash: c.SourceRevision, Status: "pending", CreatedAt: time.Now()}))
	after, err := gates.Get(ctx, next.ID)
	require.NoError(t, err)
	require.Equal(t, "pending", after.Status)
}
