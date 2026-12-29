package evidence

import "testing"

func BenchmarkServingDictionary(b *testing.B) {
	plan, ok := DefaultServingRoutes().Resolve("dictation-dictionary-v5")
	if !ok {
		b.Fatal("missing declared dictionary")
	}
	b.ReportAllocs()
	for b.Loop() {
		plan.Apply("Rulee runs Whisper Flow and Kubernetes locally on Tuesday.")
	}
}

func TestServingDictionaryOrderAndEdits(t *testing.T) {
	plan := ServingRouteContract{
		Transforms: []string{"dictionary"},
		Dictionary: []DictionaryEntry{{"a.b", "next"}, {"next", "$1"}},
	}
	texts := []string{"A.B a.b, next! axb", "éa.b a.b_ a.b\u0301 a.b界", "a.b\na.b"}
	plan.ApplyBatch(texts)
	for i, want := range []string{"$1 $1, $1! axb", "éa.b a.b_ a.b\u0301 a.b界", "$1\n$1"} {
		if texts[i] != want {
			t.Errorf("batch[%d] = %q, want %q", i, texts[i], want)
		}
	}
	original := plan.SHA256()
	plan = plan.prepared()
	if plan.SHA256() != original {
		t.Fatal("compiled patterns changed the contract identity")
	}
	plan.Dictionary[0].From = "hello"
	plan.Dictionary[1].To = "done"
	if plan.SHA256() == original || plan.Apply("A.B HELLO") != "A.B done" {
		t.Fatal("contract edits must update both identity and output")
	}
	plan.Dictionary[0], plan.Dictionary[1] = plan.Dictionary[1], plan.Dictionary[0]
	if got := plan.Apply("hello"); got != "next" {
		t.Fatalf("reordered dictionary returned %q", got)
	}
	plan.Transforms = []string{"cleanup"}
	if got := plan.Apply(" hello "); got != "hello" {
		t.Fatalf("inactive dictionary rewrote text to %q", got)
	}
}

func TestServingDictionaryConcurrentResolution(t *testing.T) {
	const id = "dictation-dictionary-v5"
	shared, _ := DefaultServingRoutes().Resolve(id)
	for range 8 {
		t.Run("independent", func(t *testing.T) {
			t.Parallel()
			local, _ := DefaultServingRoutes().Resolve(id)
			local.Dictionary[0].To = "edited"
			local.Transforms[0] = "dictionary"
			for _, route := range DefaultServingRoutes().List() {
				if route.RouteID == id {
					route.Dictionary[0].To = "another edit"
				}
			}
			if got := shared.Apply("Acne Corporation\nRulee"); got != "Acme Corporation Vrooli" {
				t.Fatalf("shared route changed to %q", got)
			}
		})
	}
}
