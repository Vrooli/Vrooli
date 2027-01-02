package execution

import (
	"context"
	"os"
	"testing"
	"time"
)

const document = `<!doctype html><base href="/"><a href="#section">My files</a><main id="section" tabindex="-1">Results</main>`
const page = "https://demo.invalid/product?q=hello"

// [REQ:SEO-EXECUTION]
func TestCandidate(t *testing.T) {
	tasks := []Task{{ID: "capture-navigation"}}
	links := []Link{{"#section", "fail"}}
	for _, address := range []string{page, "https://demo.invalid/"} {
		c := Propose([]byte(document), address, tasks, links)
		if (c != nil) != (address == page) {
			t.Fatalf("incorrect base resolution for %s", address)
		}
		if c != nil {
			if c.Changes[0].To != page+"#section" {
				t.Fatal(c)
			}
			if os.Getenv("SEO_BROWSER_TEST") == "1" && !c.Verify(context.Background(), page, []byte(document)) {
				t.Fatal(c.Checks)
			}
			if c.Verify(context.Background(), page, []byte("stale")) {
				t.Fatal("accepted changed source")
			}
		}
	}
	if Propose([]byte(document), page, []Task{{ID: "unrelated"}}, links) != nil {
		t.Fatal("unselected patch")
	}
	if Propose([]byte(document+document), page, tasks, links) != nil {
		t.Fatal("ambiguous target")
	}
}
func TestReview(t *testing.T) {
	r := Review{Brief: Brief{ProjectID: "p", Tasks: []Task{{ID: "a", Title: "A"}}}, ReviewID: "r", Revision: 1, ExpiresAt: time.Now().Add(time.Minute), Effects: []string{"draft", "test", "patch"}}
	s := Start{ProjectID: "p", ReviewID: "r", Revision: 1, Effects: []string{"draft"}}
	if !r.Brief.Valid() || s.Validate(r, 1) != nil || s.Validate(r, 2) == nil {
		t.Fatal("revision guard")
	}
	for _, effects := range [][]string{nil, {"test"}, {"draft", "draft"}, {"agent"}, {"publish"}} {
		s.Effects = effects
		if s.Validate(r, 1) == nil {
			t.Fatal(effects)
		}
	}
	r.Note = "api_key=123"
	if r.Brief.Valid() {
		t.Fatal("sensitive brief")
	}
}
