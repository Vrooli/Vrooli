package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"video-studio/internal/store"
)

func TestReviewedMasterKeepsItsBytes(t *testing.T) {
	env := newTestEnv(t)
	const work = "/api/v1/works/flight"
	const cut = "/api/v1/versions/flight-a"
	dir := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return "file://" + path
	}
	post := func(url string, body any, status int) []byte {
		r, raw := env.req(t, http.MethodPost, url, body, nil)
		if r.StatusCode != status {
			t.Errorf("%s returned %d want %d %.170s", url, r.StatusCode, status, raw)
		}
		return raw
	}
	post("/api/v1/works", map[string]any{"id": "flight", "title": "Flight"}, 201)
	source := file("flight.mp4", "first")
	v := decode[store.Version](t, post(work+"/versions", map[string]any{"id": "flight-a", "uri": source, "width": 400, "height": 200}, 201))
	loc := "/api/v1/locations/" + v.Media[0].Locations[0].ID
	post(cut+"/reviews", map[string]any{"rating": 8.5, "feedback": "Only the first export"}, 201)
	// Editing a file in place must not smuggle new bytes into a review or release.
	changed := file("flight.mp4", "other")
	if r, raw := env.req(t, http.MethodGet, cut+"/content", nil, map[string]string{"Range": "bytes=0-3"}); r.StatusCode != 409 {
		t.Errorf("served changed bytes %d %.80s", r.StatusCode, raw)
	}
	var reached atomic.Int32
	assets := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		http.Error(w, "should not reach Asset Studio", 500)
	}))
	defer assets.Close()
	post(loc+"/promote-asset", map[string]any{"asset_studio_url": assets.URL, "alt_text": "Flight"}, 409)
	if reached.Load() > 0 {
		t.Error("sent substituted media for asset ingestion")
	}
	post(loc+"/promote", map[string]any{}, 409)
	var check struct {
		Verified bool
		Location store.Location
		Error    struct {
			Code    string
			Message string
		}
	}
	if err := json.Unmarshal(post(loc+"/verify", nil, 409), &check); err != nil {
		t.Fatal(err)
	}
	if check.Verified || check.Location.Available == nil || *check.Location.Available || check.Error.Code != "different_cut" || check.Error.Message == "" {
		t.Errorf("reported mismatched file verified %+v", check)
	}
	post(cut+"/locations", map[string]any{"uri": file("alt.mp4", "other")}, 409)
	post(work+"/versions", map[string]any{"id": "flight-a", "uri": changed}, 409)
	post(work+"/versions", map[string]any{"id": "flight-a", "sha256": "not-the-original"}, 409)
	for _, tc := range []struct {
		uri    string
		status int
		code   string
	}{
		{"file://" + filepath.Join(dir, "missing.mp4"), 422, "source_unavailable"},
		{"remote://example.invalid/remote.mp4", 422, "reference_only"},
	} {
		registered := decode[store.Location](t, post(cut+"/locations", map[string]any{"uri": tc.uri}, 201))
		result := decode[struct {
			Verified bool
			Error    struct{ Code string }
		}](t, post("/api/v1/locations/"+registered.ID+"/verify", nil, tc.status))
		if result.Verified || result.Error.Code != tc.code {
			t.Errorf("verification %v", result)
		}
	}
	// A matching copy restores playback even if an earlier location went stale.
	backup := file("backup.mp4", "first")
	post(cut+"/locations", map[string]any{"uri": backup}, 201)
	got, err := env.store.GetVersion(context.Background(), "flight-a")
	if err != nil || got.Sha256 != v.Sha256 || len(got.Reviews) != 1 || got.Width != 400 || got.Media[0].Sha256 != v.Sha256 {
		t.Errorf("mutated identity or reputation: %+v %v", got, err)
	}
	if r, raw := env.req(t, http.MethodGet, cut+"/content", nil, nil); r.StatusCode != 200 || string(raw) != "first" {
		t.Errorf("unable to read matching copy %d %.100s", r.StatusCode, raw)
	}
	// New exports remain admissible as new versions, including same-second uploads.
	one := decode[store.Version](t, post(work+"/versions", map[string]any{"uri": changed}, 201))
	two := decode[store.Version](t, post(work+"/versions", map[string]any{"uri": backup}, 201))
	if one.ID == two.ID || one.Sha256 == v.Sha256 || len(one.Reviews) != 0 {
		t.Fatal("new versions collided or inherited reviews")
	}
}

func TestOnlyCurrentOperatorReviewCanProveTheCut(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	syncReviewStage(t, env)
	film := createQualityProduction(t, env, map[string]any{"id": "swallow"})
	v := createQualityVersion(t, env, film.ID, "flight36", "review", 30, "original")
	syncQualitySnapshots(t, env, "project")
	rate := func(who string, n any, scale float64, decision, comment string) {
		t.Helper()
		r, raw := env.req(t, http.MethodPost, "/api/v1/versions/"+v.ID+"/reviews", map[string]any{"reviewer": who, "rating": n, "scale": scale, "decision": decision, "feedback": comment}, nil)
		if r.StatusCode != 201 {
			t.Fatalf("review %d %s", r.StatusCode, raw)
		}
	}
	check := func(stage string, expected bool) {
		t.Helper()
		res, _ := env.req(t, http.MethodPost, "/api/v1/productions/"+film.ID+"/stages/review", map[string]any{"status": "passed", "artifact": map[string]any{"review": map[string]any{"version_id": v.ID, "operator_rating": 10, "decision": "publish_as_is"}}}, nil)
		if (res.StatusCode == 200) != expected || (!expected && res.StatusCode != 422) {
			t.Errorf("%s gate returned %d", stage, res.StatusCode)
		}
		for _, p := range []string{"formats/ui-launch-film", "quality/trust", "review/queue?status=publish_ready"} {
			r, raw := env.req(t, http.MethodGet, "/api/v1/"+p, nil, nil)
			if r.StatusCode != 200 {
				t.Fatalf("%s %d %.120s", p, r.StatusCode, raw)
			}
			data := decode[map[string]any](t, raw)
			var count float64
			switch p {
			case "quality/trust":
				count = data["totals"].(map[string]any)["approved_versions"].(float64)
			case "formats/ui-launch-film":
				count, _ = data["proof_count"].(float64)
			default:
				count = float64(len(data["items"].([]any)))
			}
			if (count == 1) != expected || count > 1 {
				t.Errorf("%s %s approved %v", stage, p, count)
			}
		}
	}
	rate("auto", 10, 10, "publish_as_is", "machine")
	check("automatic", false)
	rate("operator", 10, 100, "publish_as_is", "10/100")
	check("ten percent", false)
	rate("operator", 5, 5, "publish_as_is", "5/5")
	check("scaled", true)
	rate("operator", nil, 10, "", "plain comment")
	check("comment", true)
	rate("operator", nil, 10, "hold", "wait")
	check("withheld", false)
	rate("operator", 10, 10, "", "score only")
	check("split vote", false)
	rate("operator", 10, 10, "publish_as_is", "eligible")
	rate("operator", 10, 10, "publish_as_is", "reread")
	check("one proof", true)
	r, raw := env.req(t, http.MethodPost, "/api/v1/quality/findings", map[string]any{"version_id": v.ID, "facet": "visuals", "severity": "high", "statement": "The pen disappears."}, nil)
	if r.StatusCode != 201 {
		t.Fatal(string(raw))
	}
	check("blocked", false)
}

func TestCommentOnAnotherCutCannotTransferProductionOrApproval(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	syncReviewStage(t, env)
	p := createQualityProduction(t, env, map[string]any{"id": "unrelated"})
	v := createQualityVersion(t, env, "paper", "paper-one", "review", 10, "original")
	create := func(uri string, body map[string]any, status int) {
		t.Helper()
		r, raw := env.req(t, http.MethodPost, uri, body, nil)
		if r.StatusCode != status {
			t.Errorf("%s got %d want %d %.200s", uri, r.StatusCode, status, raw)
		}
	}
	create("/api/v1/versions/"+v.ID+"/reviews", map[string]any{"rating": 10, "decision": "publish_as_is"}, 201)
	root := "/api/v1/productions/" + p.ID + "/stages/"
	create(root+"script", map[string]any{"artifact": map[string]any{"reference": v.ID}}, 200)
	create(root+"review", map[string]any{"status": "passed", "artifact": map[string]any{"review": map[string]any{"version_id": v.ID, "operator_rating": 10, "decision": "publish_as_is"}}}, 422)
	syncQualitySnapshots(t, env, "project")
	var id string
	if err := env.store.DB().QueryRow("SELECT production_id FROM production_snapshots WHERE version_id=?", v.ID).Scan(&id); err != nil || id != "" {
		t.Fatalf("cross-linked production %q %v", id, err)
	}
}

func TestPlannedValuesAreNotMeasuredOutcomes(t *testing.T) {
	env := newTestEnv(t)
	syncQualityRegistries(t, env)
	p := createQualityProduction(t, env, map[string]any{"id": "exercise"})
	for i, tc := range []struct {
		status  string
		outcome map[string]any
	}{
		{"planned", map[string]any{"views": 42, "measured_at": "2026-12-01"}},
		{"published", map[string]any{"notes": "might go viral", "measured_at": "2026-12-01"}},
		{"published", map[string]any{"views": 100, "measured_at": "next year"}},
		{"produced", map[string]any{"views": 20, "measured_at": "2099-01-01"}},
		{"published", map[string]any{"hook_rate": 1.7, "measured_at": "2026-12-01"}},
		{"produced", map[string]any{"hook_rate": 0.0, "measured_at": "2026-12-01"}},
	} {
		_, err := env.store.CreateVariant(context.Background(), store.ProductionVariant{ProductionID: p.ID, Axis: "hook", Value: string(rune(65 + i)), Status: tc.status, Outcome: tc.outcome})
		if err != nil {
			t.Fatal(err)
		}
	}
	rows, err := env.store.ListOutcomes(context.Background(), "", p.Campaign)
	if err != nil || len(rows) != 1 || rows[0].Outcome["hook_rate"] != 0.0 {
		t.Fatalf("expected a single reported zero, got %d %v", len(rows), err)
	}
}
