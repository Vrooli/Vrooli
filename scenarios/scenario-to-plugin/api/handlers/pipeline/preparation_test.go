package pipeline

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	evidence "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence"
	evidenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence/evidencev1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

type pluginReports struct {
	evidenceconnect.UnimplementedEvidenceServiceHandler
	reports chan *connect.Request[evidence.ReportTargetVerdictRequest]
}

func (s pluginReports) ReportTargetVerdict(_ context.Context, q *connect.Request[evidence.ReportTargetVerdictRequest]) (*connect.Response[evidence.ReportTargetVerdictResponse], error) {
	s.reports <- q
	return connect.NewResponse(&evidence.ReportTargetVerdictResponse{Verdict: q.Msg.Verdict}), nil
}

func TestPreparationAndManagedEvidence(t *testing.T) {
	app := os.Getenv("VROOLI_PLUGIN_CLIENT_SCENARIO")
	if app == "" {
		t.Skip("select a built service client")
	}
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	out := t.TempDir()
	reports := pluginReports{reports: make(chan *connect.Request[evidence.ReportTargetVerdictRequest], 4)}
	path, reporter := evidenceconnect.NewEvidenceServiceHandler(reports)
	api := http.NewServeMux()
	api.Handle(path, reporter)
	manager := httptest.NewServer(api)
	defer manager.Close()
	t.Setenv("PLUGIN_DEPLOYMENT_PROFILES", `{"`+app+`":"release"}`)
	t.Setenv("DEPLOYMENT_MANAGER_API_BASE", manager.URL)
	t.Setenv("PLUGIN_REGISTRY", "https://registry.example/team/tool")
	t.Setenv("SCENARIO_TO_PLUGIN_SCANNER_FINDINGS", "[]")
	t.Setenv("SCENARIO_TO_PLUGIN_SCANNER_DIGEST", "sha256:"+strings.Repeat("a", 64))
	managed := t.TempDir()
	t.Setenv("SCENARIO_TO_PLUGIN_ATTESTATION_DIR", managed)
	call := func(q *preparationInput) preparation {
		t.Helper()
		// New handlers force use of the durable owner package record.
		h := newHandler(scenarioRepoRoot(t), db, func(context.Context) (string, error) { return out, nil })
		h.evidenceAuthorization = fakeReader
		router := mux.NewRouter()
		h.Module().Mount(router)
		body, _ := json.Marshal(q)
		method := "POST"
		if q == nil {
			method = "GET"
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/preparation/"+app+"?profile=release", bytes.NewReader(body)))
		require.Equal(t, 200, w.Code, w.Body.String())
		var data preparation
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &data))
		require.NotContains(t, w.Body.String(), out)
		require.NotContains(t, w.Body.String(), managed)
		return data
	}
	t.Setenv(provenanceKeyEnv, "")
	require.False(t, call(nil).ProvenanceConfigured)
	private := testSourceAuthority(t)
	config := call(nil)
	require.True(t, config.ProvenanceConfigured)
	require.True(t, config.Eligible)
	require.Equal(t, "https://registry.example/v2/team/tool/manifests/stable", config.Coordinate)
	revision := strings.Repeat("c", 40)
	composed := call(&preparationInput{Action: "compose", SourceRevision: revision})
	require.Empty(t, composed.Blocker)
	require.True(t, composed.Candidate.Rehearsed)
	require.Empty(t, reports.reports)
	c := composed.Candidate
	q := preparationInput{Action: "qualify", SourceRevision: revision, PackageID: c.ID, Digest: c.Digest, Coordinate: config.Coordinate}
	require.Equal(t, "PLG-ATTEST-SCAN", call(&q).Candidate.Blocker)
	t.Setenv("SCENARIO_TO_PLUGIN_SCANNER_DIGEST", c.Digest)
	require.Equal(t, "PLG-ATTEST-TOOLING", call(&q).Candidate.Blocker)
	require.Empty(t, reports.reports)
	writeLocalManagedEvidence(t, managed, c.Digest)
	signTestSource(t, private, app, strings.Repeat("e", 40), c.Digest)
	require.Equal(t, "PLG-ATTEST-PROVENANCE", call(&q).Candidate.Blocker)
	require.Empty(t, reports.reports, "wrong source was reported to deployment manager")
	signTestSource(t, private, app, revision, c.Digest)
	checked := call(&q)
	require.True(t, checked.Candidate.SourceVerified)
	require.True(t, checked.Candidate.Reported, "%+v", checked.Candidate)
	require.Len(t, reports.reports, 1)
	sent := <-reports.reports
	require.Equal(t, "Bearer fixture", sent.Header().Get("Authorization"))
	require.Equal(t, "release", sent.Msg.ProfileId)
	require.Equal(t, revision, sent.Msg.GitCommitHash)
	require.Equal(t, c.ID, sent.Msg.Verdict.RunId)
	require.Equal(t, "tool", sent.Msg.Verdict.Target.Platform)
	require.Len(t, sent.Msg.Verdict.Refs, 4)
	require.Equal(t, c.Digest, sent.Msg.Verdict.Refs[0].Checksum)
	reader := mux.NewRouter()
	newHandler(scenarioRepoRoot(t), db, nil).Module().Mount(reader)
	for _, digest := range []string{c.Digest, "sha256:" + strings.Repeat("f", 64)} {
		w := httptest.NewRecorder()
		reader.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/preparation/"+app+"?profile=release&download="+c.ID+"&sha256="+strings.TrimPrefix(digest, "sha256:"), nil))
		if digest == c.Digest {
			require.Equal(t, 200, w.Code)
			require.Equal(t, digest, fmt.Sprintf("sha256:%x", sha256.Sum256(w.Body.Bytes())))
			require.Equal(t, "application/gzip", w.Header().Get("Content-Type"))
		} else {
			require.Equal(t, 409, w.Code)
		}
	}
}

func TestReleaseGateRequiresExactPluginRun(t *testing.T) {
	t.Setenv("PLUGIN_DEPLOYMENT_PROFILES", `{"vega":"release"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response, err := structpb.NewValue(map[string]any{"profile_id": "release", "git_commit_hash": "commit", "ready": true, "targets": []any{map[string]any{"target": map[string]any{"ramp": "scenario-to-plugin", "platform": "tool", "os": "linux"}, "evidence_run_id": "current", "evidence_disposition": common.Disposition_DISPOSITION_PASSED.String(), "approval_status": "approved"}}})
		if err != nil {
			t.Error(err)
		}
		encoded, err := proto.Marshal(response)
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(encoded)
	}))
	defer server.Close()
	t.Setenv("DEPLOYMENT_MANAGER_API_BASE", server.URL)
	h := &handler{gateAuthorization: fakeReader}
	for _, run := range []string{"old", "current"} {
		ok, err := h.releaseGate(t.Context(), "vega", "commit", "release", run)
		require.NoError(t, err)
		require.Equal(t, run == "current", ok)
	}
}
