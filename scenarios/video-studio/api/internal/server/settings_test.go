package server

import (
	"github.com/vrooli/api-core/studioreview"
	"testing"
)

func TestReviewSettingsAndVideoBacklog(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	srv := New(env.store, env.resolver)
	cfg, n, err := srv.loadReviews(t.Context())
	if err != nil || cfg != studioreview.Defaults(10) || n != 0 {
		t.Fatalf("initial settings %+v pending %d err %v", cfg, n, err)
	}
	v := createQualityVersion(t, env, "scheduled", "scheduled-v1", "deliverable", 42, "scheduled-sha")
	cfg.Sessions = 2
	cfg.Notifications = false
	const path = "/api/v1/settings/review"
	if resp, raw := env.req(t, "POST", path, cfg, nil); resp.StatusCode != 200 {
		t.Fatalf("save %s", raw)
	}
	bad := cfg
	bad.Sessions = 4
	if resp, _ := env.req(t, "POST", path, bad, nil); resp.StatusCode != 400 {
		t.Fatal("accepted excessive sessions")
	}
	_, raw := env.req(t, "GET", path, nil, nil)
	if decode[struct{ Settings studioreview.Settings }](t, raw).Settings != cfg {
		t.Fatalf("unexpected readback %s", raw)
	}
	got, n, err := New(env.store, env.resolver).loadReviews(t.Context())
	if err != nil || got != cfg || n != 1 {
		t.Fatalf("settings %+v pending %d err %v", got, n, err)
	}
	if resp, raw := env.req(t, "POST", "/api/v1/versions/"+v.ID+"/reviews", map[string]any{"reviewer": "operator", "rating": 10, "scale": 10, "decision": "publish_as_is"}, nil); resp.StatusCode != 201 {
		t.Fatalf("review %s", raw)
	}
	if n, err := srv.pendingVideoReviews(t.Context()); err != nil || n != 0 {
		t.Fatalf("approved video pending %d err %v", n, err)
	}
}
