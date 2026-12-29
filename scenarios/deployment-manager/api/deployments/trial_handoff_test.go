package deployments

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	releaseSchema "deployment-manager/internal/releases"
	"deployment-manager/internal/shops"
	"deployment-manager/releases"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
)

type handoffReleases struct {
	releases.Repository
	current *releases.Release
}

func (r *handoffReleases) Get(context.Context, string) (*releases.Release, error) {
	return r.current, nil
}

type queuedHandoff struct{}

func (queuedHandoff) Call(context.Context, ramp.ShopRequest) (string, string, error) {
	return "waiting", "queued", nil
}

// Exercise both decisions through the real shop ledger, worker gate and
// HTTP publisher. The local website fixture owns only the remote responses.
func TestTrialHandoffNeedsDistinctWiderDecision(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(shops.Schema() + releaseSchema.Schema()); err != nil {
		t.Fatal(err)
	}
	ledger := shops.Ledger{DB: db}
	var trials, promotions atomic.Int32
	var current atomic.Pointer[ChannelHead]
	head := ChannelHead{AppKey: "demo", VariantKey: "default", Revision: 7, ArtifactIDs: map[string]int64{"linux": 40}, ArtifactVersions: map[string]string{"linux": "1.0.0"}}
	current.Store(&head)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/admin/remote-profiles" {
			json.NewEncoder(w).Encode([]ramp.RemoteProfile{{ID: 5, Tag: "site"}})
			return
		}
		var proxy struct {
			Path string
			Body map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&proxy); err != nil {
			t.Error(err)
			return
		}
		b := proxy.Body
		switch proxy.Path {
		case "/admin/download-channels/trial":
			trials.Add(1)
			if b["action"] != "start" || b["artifact_id"] != float64(41) || b["release_id"] != "limited" || b["expected_revision"] != float64(7) {
				t.Error(b)
			}
			json.NewEncoder(w).Encode(Trial{Revision: 7, ArtifactID: 41, State: "testing", Version: "2.0.0", Limit: 10})
		case "/admin/download-channels/head":
			json.NewEncoder(w).Encode(current.Load())
		case "/admin/download-channels/promote":
			promotions.Add(1)
			ids, _ := b["artifact_ids"].(map[string]any)
			if b["release_id"] != "wider" || ids["linux"] != float64(42) || b["expected_revision"] != float64(7) {
				t.Error(b)
			}
			b["revision"] = 8
			b["predecessor_revision"] = 7
			json.NewEncoder(w).Encode(b)
		default:
			t.Errorf("unexpected proxy call %s", proxy.Path)
			http.Error(w, "unexpected", 400)
		}
	}))
	defer server.Close()
	rel := &releases.Release{ID: "limited", ProfileID: "p", IdempotencyKey: "first", ReleaseVersion: "2.0.0", Channel: "stable", CandidateID: "candidate", ArtifactDigest: "sha256:manifest", DestinationRevisionID: "destination", AuthorizationEpoch: 1, ReadinessReviewKey: "review"}
	dest := &releases.DestinationRevisionRecord{Revision: releases.DestinationRevision{ExpectedChannelRevision: "7"}}
	o := Orchestrator{trialLedger: ledger, releasesRepo: &handoffReleases{current: rel}, releaseIdentity: &candidateIdentityFake{destination: dest},
		lpbsClient: &HTTPLPBSReleaseClient{baseURL: server.URL, serviceSecret: "test", httpClient: server.Client()},
		websiteGate: func(ctx context.Context, r *releases.Release, app, platform, digest, previous string) (ramp.ShopRequest, error) {
			if previous != "1.0.0" {
				return ramp.ShopRequest{}, fmt.Errorf("untested predecessor")
			}
			return ledger.AuthorizedOpen(ctx, r.IdempotencyKey, r.ProfileID, app, platform, r.ReleaseVersion, digest, r.Channel, r.ReadinessReviewKey)
		}}
	q := ramp.ShopRequest{Key: "first", App: "demo", Profile: "p", Platform: "linux", Channel: "stable", Shop: "linux", Action: "open", Version: rel.ReleaseVersion, Digest: "sha256:file", ApprovalID: "review", Audience: "first_ten", Compatibility: "compatible", Predecessor: 7}
	publish := func(id int64) (*Trial, error) {
		request := DeployDesktopRequest{AuthorizationCheck: func(context.Context) error { return nil }, ProfileID: "p", ReleaseID: rel.ID, ReleaseVersion: rel.ReleaseVersion, ReadinessReviewKey: "review", CandidateID: "candidate", ArtifactDigest: rel.ArtifactDigest, DestinationRevisionID: "destination", AuthorizationEpoch: 1, ExpectedArtifactDigests: map[string]string{"linux-x64": "file"}}
		return o.promoteWebsite(ctx, request, "demo", "site", "demo", "stable", []PipelineDeployArtifact{{Platform: "linux-x64", ArtifactID: id, SHA512: "same-bytes", DestinationObject: "demo.AppImage"}})
	}
	if _, err := ledger.Call(ctx, q, queuedHandoff{}); err != nil {
		t.Fatal(err)
	}
	assertBlocked := func(id int64) {
		t.Helper()
		for name, change := range map[string]func(*ChannelHead){
			"halted":           func(h *ChannelHead) { h.Halted = true },
			"withdrawn":        func(h *ChannelHead) { h.Withdrawn = true },
			"other app":        func(h *ChannelHead) { h.AppKey = "other" },
			"other channel":    func(h *ChannelHead) { h.VariantKey = "beta" },
			"new revision":     func(h *ChannelHead) { h.Revision++ },
			"missing file":     func(h *ChannelHead) { h.ArtifactIDs = nil },
			"old provider":     func(h *ChannelHead) { h.ArtifactVersions = nil },
			"untested version": func(h *ChannelHead) { h.ArtifactVersions = map[string]string{"linux": "1.5.0"} },
		} {
			altered := head
			change(&altered)
			current.Store(&altered)
			if _, err := publish(id); err == nil {
				t.Fatalf("accepted %s for %d", name, id)
			}
		}
		current.Store(&head)
	}
	assertBlocked(41)
	if trials.Load() != 0 || promotions.Load() != 0 {
		t.Fatal("provider write before verification")
	}
	if trial, err := publish(41); err != nil || trial == nil || trial.State != "testing" || promotions.Load() != 0 {
		t.Fatal(trial, err)
	}
	if receipt, err := ledger.Call(ctx, q, queuedHandoff{}); err != nil || receipt.State != "small_test" {
		t.Fatal(receipt, err)
	}
	rel.ID = "wider"
	if _, err := publish(42); err == nil {
		t.Fatal("trial decision reused")
	}
	rel.IdempotencyKey = "second"
	q.Key = "second"
	q.Audience = "everyone"
	ready := Trial{Revision: 7, ArtifactID: 41, State: "ready", Version: q.Version, Limit: 10, Admitted: 10, Opened: 10}
	if !ready.AllowsAudience(q) {
		t.Fatal("matching wider decision blocked")
	}
	if _, err := ledger.Call(ctx, q, queuedHandoff{}); err != nil {
		t.Fatal(err)
	}
	assertBlocked(42)
	dest.Revision.ExpectedChannelRevision = "6"
	if _, err := publish(42); err == nil {
		t.Fatal("stale destination accepted")
	}
	dest.Revision.ExpectedChannelRevision = "7"
	if trial, err := publish(42); err != nil || trial != nil || trials.Load() != 1 || promotions.Load() != 1 {
		t.Fatal(trial, err, trials.Load(), promotions.Load())
	}
}
