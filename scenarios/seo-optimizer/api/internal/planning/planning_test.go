package planning

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// [REQ:SEO-EDITORIAL]
func TestPlanDependencies(t *testing.T) {
	a := Task{ID: "a", Title: "First", Day: "2028-02-29", Min: 20, Type: 1, Proof: "test", Question: "How?", Path: "/guide"}
	b := a
	b.ID = "b"
	b.After = a.ID
	test := func(ok bool, a, b Task) {
		raw, _ := json.Marshal(Board{Limit: 10, Tasks: []Task{a, b}})
		if err := Validate(raw); (err == nil) != ok {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	test(true, a, b) // Capacity is a warning, not a hard constraint.
	b.Receipt = "yes"
	test(false, a, b)
	b.Receipt = ""
	a.After = b.ID
	test(false, a, b)
	a.After = ""
	b.Day = "2028-02-28"
	test(false, a, b)
	b.Day = "2029-02-29"
	test(false, a, b)
	b.Day = a.Day
	b.Target = "2027-12-12"
	test(false, a, b)
	b.Target = ""
	for _, p := range []string{"//other.test", "/%2fexample.org", "/a?x", "/\\host", "/a#b"} {
		b.Path = p
		test(false, a, b)
	}
}

func TestCampaignRoundtrip(t *testing.T) {
	var w workspace
	if err := json.Unmarshal([]byte(`{"revision":7,"state":{"other":123,"s":{"name":"Campaign","accounts":[{"p":"Website","h":"Shop","mode":"Ready"}],"posts":[],"unknown":"intact"}}}`), &w); err != nil {
		t.Fatal(err)
	}
	writes := 0
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			writes++
			var next workspace
			if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
				t.Error(err)
			}
			if next.Revision != w.Revision || string(next.State["other"]) != "123" {
				t.Error("campaign overwrite")
			}
			var s struct {
				Unknown string
				Posts   []post
			}
			if err := json.Unmarshal(next.State["s"], &s); err != nil || s.Unknown != "intact" || len(s.Posts) != 1 || s.Posts[0].Art != 4 {
				t.Errorf("invalid campaign %s", next.State["s"])
			}
			w = next
			w.Revision++
		}
		json.NewEncoder(out).Encode(w)
	}))
	defer server.Close()
	c := Command{Action: "propose", Version: 7, Caption: "Read this", Time: "12:30"}
	run := func() (any, error) {
		return c.channel(t.Context(), server.URL, "https://example.org/article", "project-1", Task{Title: "Guide", Target: "2029-02-20"})
	}
	result, err := run()
	if err != nil || result.(post).Status != "Review" {
		t.Fatal(result, err)
	}
	if _, err = run(); err == nil {
		t.Fatal("stale campaign allowed")
	}
	c.Version = 8
	if _, err = run(); err == nil {
		t.Fatal("duplicate proposed")
	}
	c.Action = "cancel"
	result, err = run()
	if err != nil || result.(post).Status != "Canceled" || writes != 2 {
		t.Fatal(result, err)
	}
}

func TestReviewUsesStableRevision(t *testing.T) {
	task := Task{Title: "Proof", Day: "2027-02-04", Min: 35}
	a := request("example", task)
	if !a.AskFirst || a.Kind != "page_review" || a.SourceRevision != request("example", task).SourceRevision {
		t.Fatal(a)
	}
	task.Day = "2027-02-05"
	if request("example", task).SourceRevision == a.SourceRevision {
		t.Fatal("reschedule must update the request")
	}
}
