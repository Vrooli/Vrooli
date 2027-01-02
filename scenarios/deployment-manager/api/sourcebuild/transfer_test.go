package sourcebuild

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/authz"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

const (
	transferTokenA = "transfer-session-a"
	transferTokenB = "transfer-session-b"
)

func transferAuthConfig(token string) authn.Config {
	return authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken(token, "deployment-manager:write"),
	}}
}

type transferHTTP struct {
	t      *testing.T
	server *httptest.Server
}

func newTransferHTTP(t *testing.T, svc *Service) transferHTTP {
	t.Helper()
	return newTransferHTTPWithToken(t, svc, transferTokenA)
}

func newTransferHTTPWithToken(t *testing.T, svc *Service, token string) transferHTTP {
	t.Helper()
	router := mux.NewRouter()
	NewHandler(svc, func(ctx context.Context) error { return authz.RequireWrite(ctx) }).RegisterRoutes(router)
	server := httptest.NewServer(authn.Middleware(transferAuthConfig(token))(router))
	t.Cleanup(server.Close)
	return transferHTTP{t: t, server: server}
}

func (h transferHTTP) post(path string, body any, token string) (int, []byte) {
	h.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		h.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, h.server.URL+path, strings.NewReader(string(raw)))
	if err != nil {
		h.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("X-Vrooli-Local-Session", token)
	}
	response, err := h.server.Client().Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(response.Body)
	if err != nil {
		h.t.Fatal(err)
	}
	return response.StatusCode, answer
}

type boundTransfer struct {
	svc    *Service
	http   transferHTTP
	req    Request
	review string
	bound  Receipt
}

func newBoundTransfer(t *testing.T, root, repo, commit string, key releasetest.Key, anchorPath string, now *time.Time) boundTransfer {
	t.Helper()
	iso := &fakeIsolation{t: t, scenario: testScenario, version: "1.2.3", osName: "linux"}
	svc := NewService(Config{
		StateDir: filepath.Join(t.TempDir(), "state"), TempRoot: filepath.Join(t.TempDir(), "tmp"),
		LocalRoots: []string{root}, Isolation: iso, PublisherAnchorPath: anchorPath,
		Authorize: func(ctx context.Context, _ Request) error { return authz.RequireWrite(ctx) },
		Now:       func() time.Time { return *now },
	})
	server := newTransferHTTP(t, svc)
	req := Request{Scenario: testScenario, Version: "1.2.3", Repository: repo, Commit: commit}
	code, inspectBody := server.post(sourceInspectRoute, req, transferTokenA)
	if code != http.StatusOK {
		t.Fatalf("inspect status=%d body=%s", code, inspectBody)
	}
	var inspection Inspection
	if err := json.Unmarshal(inspectBody, &inspection); err != nil {
		t.Fatal(err)
	}
	req.ExecutionReviewSHA256 = inspection.ReviewSHA256
	code, buildBody := server.post(sourceBuildRoute, req, transferTokenA)
	if code != http.StatusOK {
		t.Fatalf("build status=%d body=%s", code, buildBody)
	}
	var built Receipt
	if err := json.Unmarshal(buildBody, &built); err != nil {
		t.Fatal(err)
	}
	stage, err := svc.OpenStage(built.Artifact.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	signedEntry, archive := signExistingStage(t, stage, key, false)
	code, bindBody := server.post(sourceBindRoute, bindRequestFor(req, inspection.ReviewSHA256, signedEntry, archive), transferTokenA)
	if code != http.StatusOK {
		t.Fatalf("bind status=%d body=%s", code, bindBody)
	}
	var bound Receipt
	if err := json.Unmarshal(bindBody, &bound); err != nil {
		t.Fatal(err)
	}
	if !validStageHandle(bound.StageHandle) {
		t.Fatalf("bound stage handle = %q", bound.StageHandle)
	}
	return boundTransfer{svc: svc, http: server, req: req, review: inspection.ReviewSHA256, bound: bound}
}

func transferRequestFor(bound Receipt, review string) StageTransferRequest {
	return StageTransferRequest{
		StageHandle: bound.StageHandle, ExecutionReviewSHA256: review,
		ArtifactSHA256: bound.Artifact.SHA256, ArtifactSizeBytes: bound.Artifact.SizeBytes,
		EntryName: bound.Artifact.EntryName, EntrySHA256: bound.Artifact.EntrySHA256,
		StartupProof: bound.Artifact.App.StartupProof,
	}
}

// TestStageTransferTwoTempRootHTTPIntegration exercises the real sourcebuild
// owner over loopback HTTP with producer state and consumer content in two
// unrelated temporary roots. No path from the producer root crosses the wire.
func TestStageTransferTwoTempRootHTTPIntegration(t *testing.T) {
	producerRoot, consumerRoot := t.TempDir(), t.TempDir()
	repo, commit := makeRepo(t, producerRoot, testScenario, "1.2.3", "handoff")
	key := releasetest.NewKey(t)
	anchorPath := writePublisherAnchor(t, key.PublicPEM)
	now := time.Now().UTC()
	fx := newBoundTransfer(t, producerRoot, repo, commit, key, anchorPath, &now)
	code, stageBody := fx.http.post(sourceStageRoute, transferRequestFor(fx.bound, fx.review), transferTokenA)
	if code != http.StatusOK {
		t.Fatalf("stage status=%d body=%s", code, stageBody)
	}
	var content StageTransferResponse
	if err := json.Unmarshal(stageBody, &content); err != nil {
		t.Fatal(err)
	}
	archive, err := base64.StdEncoding.DecodeString(content.ComponentArchiveBase64)
	if err != nil {
		t.Fatal(err)
	}
	if sha256Hex(archive) != fx.bound.Artifact.SHA256 || int64(len(archive)) != fx.bound.Artifact.SizeBytes ||
		sha256Hex(content.EntrySigned) != fx.bound.Artifact.EntrySHA256 {
		t.Fatalf("transferred content does not match bound receipt: %+v", content)
	}
	for name, raw := range map[string][]byte{EntryFileName: content.EntrySigned, PackageFileName: archive} {
		if err := os.WriteFile(filepath.Join(consumerRoot, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(string(stageBody), producerRoot) || strings.Contains(string(stageBody), repo) || strings.Contains(string(stageBody), fx.svc.stateDir) {
		t.Fatalf("stage response leaked a producer path")
	}
	// Replay of the consumed opaque handle is refused.
	if code, replay := fx.http.post(sourceStageRoute, transferRequestFor(fx.bound, fx.review), transferTokenA); code != http.StatusBadRequest {
		t.Fatalf("replay status=%d body=%s", code, replay)
	}
}

func TestStageTransferRefusesIncompleteWrongActorTamperedStaleAndChangedPublisher(t *testing.T) {
	root := t.TempDir()
	repo, commit := makeRepo(t, root, testScenario, "1.2.3", "handoff")
	key := releasetest.NewKey(t)
	otherKey := releasetest.NewKey(t)
	anchorPath := writePublisherAnchor(t, key.PublicPEM)
	now := time.Now().UTC()
	fx := newBoundTransfer(t, root, repo, commit, key, anchorPath, &now)

	t.Run("incomplete request", func(t *testing.T) {
		req := transferRequestFor(fx.bound, fx.review)
		req.ArtifactSHA256 = ""
		if code, body := fx.http.post(sourceStageRoute, req, transferTokenA); code != http.StatusBadRequest {
			t.Fatalf("incomplete status=%d body=%s", code, body)
		}
	})
	t.Run("wrong stage identity", func(t *testing.T) {
		req := transferRequestFor(fx.bound, fx.review)
		req.EntrySHA256 = strings.Repeat("0", 64)
		if code, body := fx.http.post(sourceStageRoute, req, transferTokenA); code != http.StatusUnprocessableEntity || !strings.Contains(string(body), CodeVerificationFailed) {
			t.Fatalf("wrong identity status=%d body=%s", code, body)
		}
	})
	t.Run("wrong actor", func(t *testing.T) {
		other := newTransferHTTPWithToken(t, fx.svc, transferTokenB)
		if code, body := other.post(sourceStageRoute, transferRequestFor(fx.bound, fx.review), transferTokenB); code != http.StatusForbidden {
			t.Fatalf("wrong actor status=%d body=%s", code, body)
		}
	})
	t.Run("legacy unauthorized caller", func(t *testing.T) {
		if code, body := fx.http.post(sourceStageRoute, transferRequestFor(fx.bound, fx.review), ""); code != http.StatusForbidden {
			t.Fatalf("unauthorized status=%d body=%s", code, body)
		}
	})
	t.Run("tampered stored stage", func(t *testing.T) {
		tampered := newBoundTransfer(t, root, repo, commit, key, anchorPath, &now)
		archivePath := filepath.Join(tampered.svc.stateDir, "artifacts", tampered.bound.Artifact.SHA256, PackageFileName)
		raw, err := os.ReadFile(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		raw[len(raw)/2] ^= 0xff
		if err := os.WriteFile(archivePath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if code, body := tampered.http.post(sourceStageRoute, transferRequestFor(tampered.bound, tampered.review), transferTokenA); code != http.StatusUnprocessableEntity || !strings.Contains(string(body), CodeVerificationFailed) {
			t.Fatalf("tampered status=%d body=%s", code, body)
		}
	})
	t.Run("changed publisher", func(t *testing.T) {
		changed := newBoundTransfer(t, root, repo, commit, key, anchorPath, &now)
		changed.svc.publisherAnchorPath = writePublisherAnchor(t, otherKey.PublicPEM)
		if code, body := changed.http.post(sourceStageRoute, transferRequestFor(changed.bound, changed.review), transferTokenA); code != http.StatusUnprocessableEntity || !strings.Contains(string(body), CodeVerificationFailed) {
			t.Fatalf("changed publisher status=%d body=%s", code, body)
		}
	})
	t.Run("stale handle", func(t *testing.T) {
		staleTime := now
		stale := newBoundTransfer(t, root, repo, commit, key, anchorPath, &staleTime)
		staleTime = now.Add(2 * stageGrantTTL)
		if code, body := stale.http.post(sourceStageRoute, transferRequestFor(stale.bound, stale.review), transferTokenA); code != http.StatusConflict || !strings.Contains(string(body), CodeReferenceChanged) {
			t.Fatalf("stale status=%d body=%s", code, body)
		}
	})
}
