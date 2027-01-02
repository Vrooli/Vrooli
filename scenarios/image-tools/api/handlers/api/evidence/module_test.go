package evidence

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"image-tools/internal/access"
	"image-tools/internal/ai"
	"image-tools/internal/capabilities"
	"image-tools/internal/evidence"
	"image-tools/internal/jobs"
	"image-tools/internal/measures"
	"image-tools/internal/models"
	"image-tools/internal/opid"
	"image-tools/internal/verdicts"
)

type fixtures map[string]jobs.Job

func (f fixtures) Get(ctx context.Context, id string) (jobs.Job, error) {
	if v, ok := f[id]; ok && v.Owner == access.Owner(ctx) {
		return v, nil
	}
	return jobs.Job{}, jobs.ErrNotFound
}

func (f fixtures) Schedule(ctx context.Context, id, action string) error {
	v, err := f.Get(ctx, id)
	if err == nil {
		v.Message = action
		f[id] = v
	}
	return err
}

func TestSelectorAndComparisonsShareAnOwnerAndMeasuredWait(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(evidence.Schema)); err != nil {
		t.Fatal(err)
	}
	reg, err := models.Parse([]byte(`{"schema_version":"1.0.0","models":[
  {"id":"amber","name":"Amber","operations":["text_to_image"],"default_for":["text_to_image"],"tier":"default","backend":"go-native","hardware":{"cpu_capable":true},"capability_labels":{"commercial_use":"yes"},"enabled":true},
  {"id":"blue","name":"Blue","size_mb_approx":100,"operations":["text_to_image"],"default_for":[],"tier":"quality","backend":"go-native","hardware":{"cpu_capable":true},"capability_labels":{"commercial_use":"yes"},"enabled":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	reg.Evidence = evidence.New(db)
	preview := &models.Previewer{Registry: reg, Probe: capabilities.FakeProbe{Host: capabilities.Host{OS: "linux", Arch: "amd64", Cores: 4}}, RightsEvaluator: func(context.Context, json.RawMessage, string) (models.RightsDecision, error) {
		return models.RightsDecision{Status: "allowed", DecisionSHA256: "fixture"}, nil
	}}
	rec := measures.NewRecorder(db)
	data := fixtures{}
	for _, item := range []struct{ id, model, seed, words string }{
		{"a", "amber", "2", "blue teapot"}, {"b", "blue", "2", "blue teapot"}, {"c", "blue", "2", "penguin"}, {"d", "blue", "7", "blue teapot"}, {"e", "amber", "2", "blue teapot"}, {"f", "blue", "2", "blue teapot"},
	} {
		body, err := json.Marshal(ai.Payload{Operation: "text_to_image", ModelID: item.model, Tier: "local-cpu", Params: map[string]string{"prompt": item.words, "seed": item.seed}})
		if err != nil {
			t.Fatal(err)
		}
		data[item.id] = jobs.Job{ID: item.id, Owner: access.Owner(ctx), State: jobs.StateSucceeded, Payload: body, ResultRef: item.id + ".png"}
		err = rec.RecordJobTrace(ctx, measures.JobTrace{JobID: item.id, ModelID: item.model, State: "succeeded", Operation: "text_to_image", Tier: "local-cpu", DurationMS: 5500, QueueWaitMS: 1000, ResultRef: item.id + ".png"})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct{ id, model, input string }{{"cut1", "amber", "tea.png"}, {"cut2", "blue", "tea.png"}, {"wrong", "blue", "another.png"}} {
		raw, err := json.Marshal(ai.Payload{Operation: opid.BackgroundRemoval, InputKey: item.input, ModelID: item.model, Tier: "local-cpu", Params: map[string]string{"seed": "7"}})
		if err != nil {
			t.Fatal(err)
		}
		data[item.id] = jobs.Job{ID: item.id, Owner: access.Owner(ctx), State: jobs.StateSucceeded, Payload: raw, ResultRef: item.id + ".png"}
		if err := rec.RecordJobTrace(ctx, measures.JobTrace{JobID: item.id, ModelID: item.model, State: "succeeded", Operation: opid.BackgroundRemoval, Tier: "local-cpu", ResultRef: item.id + ".png"}); err != nil {
			t.Fatal(err)
		}
	}
	router := mux.NewRouter()
	Module(preview, data, func(m models.Model) int64 { return 12345 }).Mount(router)
	call := func(ctx context.Context, path, body string, status int) string {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body)).WithContext(ctx)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != status {
			t.Errorf("%s %s status %d, expected %d: %s", path, body, rr.Code, status, rr.Body.String())
		}
		return rr.Body.String()
	}
	other := access.WithOwner(ctx, "another owner")
	ballot := `{"left":"a","right":"b","winner":"b"}`
	ratings := verdicts.NewRatings(db)
	call(other, "evidence/pick", `{"winner":"a"}`, 409)
	call(ctx, "evidence/pick", `{"winner":"a"}`, 204)
	if r, ok, _ := ratings.Get(ctx, "a"); !ok || r.Score != 4 || r.RatedBy != "owner-choice" {
		t.Fatalf("preference %+v", r)
	}
	if _, err := ratings.Rate(ctx, "a", 2, "preserve my note", "owner"); err != nil {
		t.Fatal(err)
	}
	call(ctx, "evidence/pick", `{"winner":"a"}`, 204)
	if r, ok, _ := ratings.Get(ctx, "a"); !ok || r.Score != 2 || r.Note != "preserve my note" {
		t.Fatalf("manual rating lost %+v", r)
	}
	call(other, "evidence/pick", ballot, 409)
	call(ctx, "evidence/pick", `{"left":"cut1","right":"wrong","winner":"cut1"}`, 409)
	call(ctx, "evidence/pick", `{"left":"cut1","right":"cut2","winner":"cut1"}`, 204)
	plain := data["a"]
	for _, flag := range []string{"cover", "private"} {
		restricted := plain
		restricted.Meta = map[string]string{flag: "true"}
		data["a"] = restricted
		call(ctx, "evidence/pick", ballot, 409)
		data["a"] = plain
	}
	call(ctx, "evidence/pick", `{"left":"a","right":"d","winner":"a"}`, 409)
	call(ctx, "evidence/pick", `{"left":"a","right":"c","winner":"c"}`, 409)
	call(ctx, "evidence/pick", `{"left":"a","right":"e","winner":"e"}`, 409)
	call(ctx, "evidence/pick", `{"left":"a","right":"b","winner":"c"}`, 409)
	call(ctx, "evidence/pick", ballot, 204)
	call(ctx, "evidence/pick", ballot, 204)
	call(ctx, "evidence/pick", `{"left":"a","right":"f","winner":"a"}`, 409)
	call(ctx, "evidence/pick", `{"left":"e","right":"f","winner":""}`, 204)
	out := call(ctx, "evidence/text_to_image?model=blue", "", 200)
	var choice explanation
	if err := json.Unmarshal([]byte(out), &choice); err != nil || choice.Model != "blue" || choice.Wins != 1 || choice.Picks != 1 || choice.Wait != 7 || choice.ModelBytes != 100<<20 || choice.PeakBytes <= choice.ModelBytes || choice.SetupBytes != 12345 || choice.Reason != "You picked it in your first comparison." || strings.Contains(out, "teapot") {
		t.Fatalf("choice=%s error=%v", out, err)
	}
	out = call(other, "evidence/text_to_image?model=blue", "", 200)
	if err := json.Unmarshal([]byte(out), &choice); err != nil || choice.Wait != 0 || choice.Picks != 0 || choice.Wins != 0 {
		t.Fatalf("leaked: %s", out)
	}
	call(other, "jobs/a/schedule", `{"action":"tonight"}`, 404)
	call(ctx, "jobs/a/schedule", `{"action":"tonight"}`, 204)
	if data["a"].Message != "tonight" {
		t.Fatal("missing schedule action")
	}
}

func TestRepairTrialsNeedTheSameSelection(t *testing.T) {
	source := ai.Payload{Operation: opid.ObjectRemoval, InputKey: "cup", MaskKey: "ring", Tier: "local-cpu", Params: map[string]string{"seed": "9"}}
	key := func(p ai.Payload) (comparisonInput, bool) {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return comparable(jobs.Job{State: jobs.StateSucceeded, ResultRef: "output", Payload: raw})
	}
	good, ok := key(source)
	if !ok {
		t.Fatal("unexpected refusal")
	}
	for _, tc := range []struct {
		reason string
		change func(*ai.Payload)
	}{
		{"missing mask", func(p *ai.Payload) { p.MaskKey = "" }},
		{"different area", func(p *ai.Payload) { p.MaskKey = "other" }},
		{"different picture", func(p *ai.Payload) { p.InputKey = "other" }},
		{"unmatched reference", func(p *ai.Payload) { p.ReferenceKey = "style" }},
		{"online result", func(p *ai.Payload) { p.Tier = "byok" }},
	} {
		p := source
		tc.change(&p)
		if other, ok := key(p); ok && other == good {
			t.Errorf("accepted %s", tc.reason)
		}
	}
}
