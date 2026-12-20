package apps

import "testing"

func TestRegistryLoadsAndDescribesEveryApp(t *testing.T) {
	if len(All()) == 0 {
		t.Fatal("the embedded registry is empty")
	}
	nooch, ok := Get("nutrition-planner")
	if !ok || !nooch.AcceptsRequests() || nooch.Placement != PlaceAuto || !nooch.NeedsMe {
		t.Fatalf("nutrition-planner = %+v", nooch)
	}
	if kind, ok := nooch.Kind(""); !ok || kind.ID != "meal_prep" || kind.DefaultMinutes <= 0 {
		t.Fatalf("default kind = %+v %v", kind, ok)
	}
	if _, ok := nooch.Kind("unknown"); ok {
		t.Fatal("an unregistered kind resolved")
	}
	portfolio, _ := Get("portfolio")
	if portfolio.AcceptsRequests() || !portfolio.RequestsTime() {
		t.Fatalf("portfolio is read by Planner, not a caller: %+v", portfolio)
	}
	storage, _ := Get("storage-manager")
	if storage.RequestsTime() || !storage.ReportsActivity("storage_job") || storage.ActivityLabel("storage_job") != "Storage job" {
		t.Fatalf("storage-manager = %+v", storage)
	}
}

func TestOriginApp(t *testing.T) {
	for ref, want := range map[string]string{
		"portfolio:evt-1":           "portfolio",
		"nutrition-planner:prep:42": "nutrition-planner",
		"unknown:1":                 "",
		"portfolio":                 "",
		"":                          "",
	} {
		if got := OriginApp(ref); got != want {
			t.Errorf("OriginApp(%q) = %q, want %q", ref, got, want)
		}
	}
	if OriginRef("nutrition-planner", "prep:42") != "nutrition-planner:prep:42" {
		t.Fatal("OriginRef")
	}
}

func TestLoadRefusesABrokenRegistry(t *testing.T) {
	for name, doc := range map[string]string{
		"repeated id":     `{"apps":[{"id":"a","displayName":"A","placement":"auto","kinds":[{"id":"k","label":"K","defaultMinutes":30}]},{"id":"a","displayName":"A","placement":"auto","kinds":[{"id":"k","label":"K","defaultMinutes":30}]}]}`,
		"bad placement":   `{"apps":[{"id":"a","displayName":"A","placement":"later","kinds":[{"id":"k","label":"K","defaultMinutes":30}]}]}`,
		"kind too short":  `{"apps":[{"id":"a","displayName":"A","placement":"auto","kinds":[{"id":"k","label":"K","defaultMinutes":1}]}]}`,
		"does nothing":    `{"apps":[{"id":"a","displayName":"A"}]}`,
		"no display name": `{"apps":[{"id":"a","placement":"auto","kinds":[{"id":"k","label":"K","defaultMinutes":30}]}]}`,
	} {
		if _, err := load([]byte(doc)); err == nil {
			t.Errorf("%s: load accepted it", name)
		}
	}
}
