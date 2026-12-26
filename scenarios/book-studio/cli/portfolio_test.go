package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConceptAndBookCommandsUseContractRoutes(t *testing.T) {
	edition := strings.Repeat("a", 64)
	item := strings.Repeat("b", 32)
	concept := `{"key":"puddle","title":"Puddle","stage":"book","featured_version":"0.1.0","version_count":1,` +
		`"thumbnail":{"style_name":"Bright","source":"preferred"},"review":{"state":"awaiting","priority":120,"reasons":["Review requested"]},` +
		`"versions":[{"edition_id":"` + edition + `","version":"0.1.0","kind":"primary","is_featured":true}],"book":{"lifecycle":"ready","edition_id":"` + edition + `"}}`
	book := `{"key":"puddle","title":"Puddle","version":"0.1.0","lifecycle":"published","listing_count":1,` +
		`"metrics":{"units":3,"revenue":{"amount":29.97,"currency":"USD"},"reviews":0,"evidence":"recorded"},` +
		`"listings":[{"id":"` + item + `","channel":"kdp","url":"https://example.test"}],"analytics_sources":[],"events":[]}`
	bodies := map[string]map[string]any{}
	t.Setenv("BOOK_STUDIO_API_TOKEN", "fixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_, _ = io.WriteString(w, `{"status":"ok"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		route := r.Method + " " + r.URL.Path
		if r.Body != nil {
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) == nil {
				bodies[route] = body
			}
		}
		switch route {
		case "GET /api/concepts":
			_, _ = io.WriteString(w, `{"counts":{"concepts":2,"awaiting":1,"attention":0,"books":1},"concepts":[`+concept+`,{"key":"legacy","title":"Legacy","review":{"state":"none","priority":0}}]}`)
		case "GET /api/concepts/puddle", "PUT /api/concepts/puddle/preferred-cover", "POST /api/concepts/puddle/complete", "POST /api/concepts/puddle/reopen":
			_, _ = io.WriteString(w, concept)
		case "GET /api/portfolio/config":
			_, _ = io.WriteString(w, `{"lifecycle":[{"id":"ready"}],"channels":[{"id":"kdp"}]}`)
		case "GET /api/books":
			_, _ = io.WriteString(w, `{"counts":{"books":1},"books":[`+book+`]}`)
		case "GET /api/books/puddle", "PATCH /api/books/puddle", "POST /api/books/puddle/listings",
			"DELETE /api/books/puddle/listings/" + item, "POST /api/books/puddle/analytics-sources",
			"DELETE /api/books/puddle/analytics-sources/" + item, "POST /api/books/puddle/events":
			_, _ = io.WriteString(w, book)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		if err := app.Run(append([]string{"--api-base", server.URL}, args...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	run("concepts", "list")
	run("concepts", "list", "--queue", "--json")
	run("concepts", "show", "puddle")
	run("concepts", "prefer-cover", "puddle", "--edition", edition, "--cover", "v2-bright")
	run("concepts", "prefer-cover", "puddle", "--clear")
	run("concepts", "complete", "puddle", "--edition", edition, "--note", "Ship it")
	run("concepts", "reopen", "puddle")
	run("books", "config")
	run("books", "list")
	run("books", "show", "puddle", "--json")
	run("books", "set", "puddle", "--lifecycle", "published", "--clear-category")
	run("books", "add-listing", "puddle", "--channel", "kdp", "--url", "https://example.test", "--label", "Paperback")
	run("books", "remove-listing", "puddle", item)
	run("books", "add-source", "puddle", "--kind", "manual", "--label", "KDP report")
	run("books", "remove-source", "puddle", item)
	run("books", "record-event", "puddle", "--kind", "sale", "--quantity", "2", "--amount", "19.98", "--currency", "USD")

	if got := bodies["PUT /api/concepts/puddle/preferred-cover"]; got["cover_slug"] != nil || len(got) != 1 {
		t.Fatalf("--clear should send only cover_slug:null, got %v", got)
	}
	if got := bodies["POST /api/concepts/puddle/complete"]; got["edition_id"] != edition || got["note"] != "Ship it" {
		t.Fatalf("complete body = %v", got)
	}
	if got := bodies["PATCH /api/books/puddle"]; got["lifecycle"] != "published" || got["category"] != nil {
		t.Fatalf("set body = %v", got)
	}
	if got := bodies["POST /api/books/puddle/events"]; got["quantity"] != float64(2) || got["amount"] != 19.98 || got["currency"] != "USD" {
		t.Fatalf("event body = %v", got)
	}
	for _, args := range [][]string{
		{"concepts", "show", "Not_A_Key"},
		{"concepts", "complete", "puddle", "--edition", "short"},
		{"concepts", "prefer-cover", "puddle"},
		{"books", "remove-listing", "puddle", "short"},
		{"books", "set", "puddle"},
		{"books", "record-event", "puddle", "--kind", "sale", "--amount", "lots"},
	} {
		if err := app.Run(append([]string{"--api-base", server.URL}, args...)); err == nil {
			t.Fatalf("%v should fail before calling the API", args)
		}
	}
}
