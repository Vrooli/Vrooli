package glossary

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every place is a screen that exists, said once.
func TestEveryPlaceIsAScreen(t *testing.T) {
	screens, err := os.ReadFile(filepath.Join("..", "..", "..", "ui", "src", "screens.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, place := range places {
		if place.ID == "" || place.Title == "" || place.Purpose == "" || len(place.Tags) == 0 || seen[place.ID] {
			t.Errorf("place = %+v", place)
		}
		seen[place.ID] = true
		if !strings.Contains(string(screens), `path: "`+place.Route+`"`) {
			t.Errorf("%s leads to %s, and there is no such screen", place.ID, place.Route)
		}
	}
}

func TestAQuestionFindsItsScreen(t *testing.T) {
	for question, want := range map[string]string{
		"where do I configure credentials": "keys",
		"setting for host safeguards":      "rules.computer",
		"undo a change":                    "changes",
		"install an app":                   "apps.more",
		"database engine":                  "apps.parts",
		"permissions of an agent":          "keys.who",
		"add another computer":             "computers",
	} {
		response, err := SearchConfiguration(context.Background(), question, "local")
		if err != nil || len(response.GetResults()) == 0 {
			t.Fatalf("%s: %v, %v", question, response, err)
		}
		if got := response.GetResults()[0]; got.GetId() != want || response.GetTarget() != "local" {
			t.Errorf("%s: %s, want %s", question, got.GetId(), want)
		}
	}
}

func TestSearchConfigurationUnknownQueryDoesNotInventResult(t *testing.T) {
	response, err := SearchConfiguration(context.Background(), "florbnax-zxcv", "local")
	if err != nil {
		t.Fatal(err)
	}
	if len(response.GetResults()) != 0 {
		t.Fatalf("unknown query returned %d results", len(response.GetResults()))
	}
}

func TestSearchGlossaryRanksTermMatchBeforeDescriptionMatches(t *testing.T) {
	response, err := Search(context.Background(), "service")
	if err != nil {
		t.Fatal(err)
	}
	if len(response.GetEntries()) < 2 {
		t.Fatalf("glossary search returned %d entries, want a term match and description matches", len(response.GetEntries()))
	}
	if got := response.GetEntries()[0].GetTerm(); got != "service.json" {
		t.Fatalf("first result = %q, want service.json ahead of broad description matches", got)
	}
}

func TestSearchGlossaryKeepsStableCatalogOrderForEqualScores(t *testing.T) {
	response, err := Search(context.Background(), "service")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"service.json", "resource", "scenario", "ollama", "health check", "port", "dependency", "lifecycle", "endpoint"}
	if len(response.GetEntries()) != len(want) {
		t.Fatalf("result count = %d, want %d: %+v", len(response.GetEntries()), len(want), response.GetEntries())
	}
	for index, term := range want {
		if got := response.GetEntries()[index].GetTerm(); got != term {
			t.Fatalf("term at %d = %q, want %q", index, got, term)
		}
	}

	empty, err := Search(context.Background(), " ")
	if err != nil {
		t.Fatal(err)
	}
	for index, term := range []string{"resource", "scenario", "service.json"} {
		if got := empty.GetEntries()[index].GetTerm(); got != term {
			t.Fatalf("empty-query term at %d = %q, want catalog order %q", index, got, term)
		}
	}
}

func TestGlossarySupportsEmptyAndFilteredQueries(t *testing.T) {
	for _, query := range []string{"", "postgres", "does-not-exist"} {
		response, err := Search(context.Background(), query)
		if err != nil || response == nil {
			t.Fatalf("query %q: %v", query, err)
		}
	}
}
