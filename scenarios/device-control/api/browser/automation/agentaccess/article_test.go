package agentaccess

import (
	"context"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"testing"
)

type articleTestTab struct{ snapshotAttachedTab }

func (t *articleTestTab) ObserveArticle(context.Context, string) (TabObservation, error) {
	t.observations.Add(1)
	return TabObservation{URL: t.observedURL, Article: &ArticleObservation{Author: "writer", Body: "Only authored material"}}, nil
}
func TestSelectedArticleScope(t *testing.T) {
	const start = "https://example.test/public/start"
	for _, tc := range []struct {
		requested, observed string
		reads               int64
		allowed             bool
	}{
		{start, start, 1, true},
		{start + "-other", start, 0, false},
		{start, start + "-other", 1, false},
		{start + "?key=secret", start, 0, false},
	} {
		p := sessionpermission.Profile{ID: "article-profile", ProfileID: "article-profile", Effect: sessionpermission.EffectObserve, Approval: sessionpermission.ApprovalNone, ProfileMode: "user_attached", URLAllow: []string{"https://example.test/*"}, View: true, MaxActions: 1}
		consent := &exactOriginConsent{origin: "https://example.test"}
		policy, err := sessionpermission.NewWithVerifiers(p, nil, consent)
		if err != nil {
			t.Fatal(err)
		}
		tab := &articleTestTab{}
		tab.observedURL = tc.observed
		e := &entry{sessionID: "article-session", permissionRef: p.ID, profile: p, policy: policy, backend: string(sessionpermission.BackendUserAttached), leaseID: "lease", ownerID: "owner", callerID: "run:reader", tabID: "1", tabURL: start, consentReceipt: "receipt", attachedTab: tab}
		b := &Broker{profiles: bridgeProfileResolver{profile: p, authorizer: policy}, caller: bridgeContextCaller{}, entries: map[string]*entry{e.sessionID: e}}
		got, err := b.Observe(withBridgeContextCaller(context.Background(), e.callerID), e.sessionID, ObserveRequest{ArticleURL: tc.requested})
		if tc.allowed != (err == nil) || tc.allowed != (got.Article != nil) || got.Text != "" || got.Screenshot != nil || tab.observations.Load() != tc.reads {
			t.Errorf("%+v, reads=%d, result=%+v, err=%v", tc, tab.observations.Load(), got, err)
		}
	}
}
