package safety

import (
	"bytes"
	"context"
	"encoding/json"
	"image-tools/internal/access"
	"image-tools/internal/safety"
	"strings"
	"testing"
)

func TestNotesLimitedToCurrentPhotoAndAllNamedPeople(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if _, err := f.d.DB.ExecContext(ctx, `CREATE TABLE photo_asset_subject(asset_id TEXT, subject_id TEXT, PRIMARY KEY(asset_id,subject_id));
        INSERT INTO photo_asset_subject VALUES('picture','first'), ('picture','second')`); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Put(ctx, "input/p", bytes.NewReader(f.sample), "image/png"); err != nil {
		t.Fatal(err)
	}
	facts := map[string]string{"picture.private": "yes", "picture.sexual": "yes", "person.real": "yes", "person.young": "no", "picture.made": "taken", "person.agreed": "no", "person.agreed_sexual": "no", "model.sell": "yes", "source.sell": "ask", "model.host": "yes"}
	f.d.PhotoFacts = func(context.Context, string, string) (string, map[string]string, error) { return "input/p", facts, nil }
	f.d.SubjectLinked = func(_ context.Context, owner, asset, person string) (bool, error) {
		return owner == access.LocalOwner && asset == "picture" && (person == "first" || person == "second"), nil
	}
	f.d.PeopleByHash = func(context.Context, string, string) (map[string][]string, error) {
		return map[string][]string{"picture": {"first", "second"}}, nil
	}
	first := `{"asset_id":"picture","subject_id":"first","scope":"likeness"}`
	second := strings.Replace(first, "first", "second", 1)
	adult := strings.Replace(first, `"likeness"`, `"sexual","adult":true`, 1)
	other := strings.Replace(adult, "first", "second", 1)
	check := func(want string) {
		t.Helper()
		res := f.request(ctx, "POST", "send/check", `{"ref":"library:picture","ok":["terms","likeness"]}`)
		var a safety.Answer
		if json.Unmarshal(res.Body.Bytes(), &a) != nil || a.Verdict != want {
			t.Fatalf("expected %s, got %s", want, res.Body)
		}
	}
	for _, c := range []context.Context{access.WithOwner(ctx, "other"), access.WithGuest(ctx), access.WithCaller(ctx, access.Actor{Kind: "app"}), access.WithCaller(ctx, access.Actor{Kind: "agent"})} {
		if w := f.request(c, "POST", "agreements", first); w.Code != 403 {
			t.Fatalf("unauthorized grant %d", w.Code)
		}
	}
	for _, data := range []string{first, second, adult} {
		if w := f.request(ctx, "POST", "agreements", data); w.Code != 204 {
			t.Fatalf("note %+v", w.Body)
		}
		check("refuse")
	}
	if w := f.request(ctx, "POST", "agreements", strings.Replace(other, "true", "false", 1)); w.Code != 422 {
		t.Fatalf("missing adult confirmation %d", w.Code)
	}
	if w := f.request(ctx, "POST", "agreements", other); w.Code != 204 {
		t.Fatal(w.Body)
	}
	check("allow")
	facts["person.young"] = "maybe"
	check("refuse")
	facts["person.young"] = "no"
	if w := f.request(ctx, "GET", "agreements?asset_id=picture", ""); w.Code != 200 || strings.Count(w.Body.String(), "recorded_at") != 4 {
		t.Fatal(w.Body)
	}
	f.d.PhotoFactsByHash = func(context.Context, string, string) (map[string]string, error) { return facts, nil }
	active, err := safety.BeginEdit(safety.WithDecisions(ctx, f.d), "composite", f.sample)
	if err != nil {
		t.Fatal(err)
	}
	if w := f.request(ctx, "DELETE", "agreements", adult); w.Code != 204 {
		t.Fatal(w.Body)
	}
	check("refuse")
	f.checker.v = safety.MinorVerdict{Action: safety.ActionFlag, Sexual: true}
	if _, _, err := safety.FinishEdit(active, f.sample); err == nil || !strings.Contains(err.Error(), "real-sexual") {
		t.Fatalf("reused withdrawn permission: %v", err)
	}
	if err := f.store.Put(ctx, "input/p", bytes.NewReader([]byte("changed")), "image/png"); err != nil {
		t.Fatal(err)
	}
	if w := f.request(ctx, "GET", "agreements?asset_id=picture", ""); strings.Contains(w.Body.String(), "recorded_at") {
		t.Fatal("permission followed a replacement")
	}
}
