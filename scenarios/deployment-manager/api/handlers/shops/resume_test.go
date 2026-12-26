package shops

import (
	"context"
	"database/sql"
	"testing"

	"deployment-manager/deployments"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/shops"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
)

type pausedWebsite struct {
	head    deployments.ChannelHead
	resumed *deployments.LPBSRecoveryRequest
}

func (p *pausedWebsite) GetChannelHead(context.Context, *deployments.Promotion) (*deployments.ChannelHead, error) {
	return &p.head, nil
}
func (p *pausedWebsite) HaltChannel(_ context.Context, r *deployments.LPBSRecoveryRequest) (*deployments.LPBSRecoveryReceipt, error) {
	p.resumed = r
	return &deployments.LPBSRecoveryReceipt{Outcome: "resumed"}, nil
}
func TestReopeningUsesUnchangedWebsiteHeadOnly(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := modules.Initialize(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
 INSERT INTO releases(id,profile_id,git_commit_hash,candidate_id,destination_revision_id,readiness_review_key,release_version,status)
 VALUES('release','profile','commit','candidate','destination','review','1','published');
 INSERT INTO release_platforms(release_id,platform,status,lpbs_artifact_id) VALUES('release','linux-x64','published',23);`); err != nil {
		t.Fatal(err)
	}
	site := &pausedWebsite{head: deployments.ChannelHead{Revision: 8, Halted: true, ArtifactIDs: map[string]int64{"linux": 24}}}
	adapter := Website{Ledger: shops.Ledger{DB: db}, Client: site, Releases: releases.NewSQLRepository(db)}
	request := ramp.ShopRequest{Key: "resume", Profile: "profile", App: "hidden", ApprovalID: "review", Channel: "stable", Platform: "linux", Version: "1"}
	target := &profiles.LPBSReleaseConfig{LPBSAppKey: "hidden", LPBSRemoteProfile: "remote"}
	identity := readiness.ReviewIdentity{CandidateCommit: "commit", AuthorizationEpoch: 1, Targets: []string{"linux-x64"}, CandidateID: "candidate", DestinationRevisionID: "destination"}
	if state, _, err := adapter.reopen(t.Context(), request, target, identity); err != nil || state != "refused" || site.resumed != nil {
		t.Fatal(state, err, site.resumed)
	}
	site.head.ArtifactIDs["linux"] = 23
	state, message, err := adapter.reopen(t.Context(), request, target, identity)
	if err != nil || state != "waiting" || site.resumed == nil || site.resumed.Halted || site.resumed.ExpectedRevision != 8 || site.resumed.RemoteProfile != "remote" {
		t.Fatal(state, message, err, site.resumed)
	}
}
