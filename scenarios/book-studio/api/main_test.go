package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

func TestEditionCatalogRequiresAuthenticatedReviewCapability(t *testing.T) {
	for _, tc := range []struct {
		name, token string
		scopes      []string
		want        int
	}{
		{name: "anonymous", scopes: []string{"book-studio:read"}, want: http.StatusUnauthorized},
		{name: "invalid credential", token: "wrong", scopes: []string{"book-studio:read"}, want: http.StatusUnauthorized},
		{name: "different scope", token: "fixture", scopes: []string{"prose-studio:read"}, want: http.StatusForbidden},
		{name: "reviewer", token: "fixture", scopes: []string{"book-studio:read"}, want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			const data = `[{"edition_id":"retained-fixture"}]`
			config := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", tc.scopes...),
			}}
			handler := reviewHandler(config, func(context.Context, io.Reader, ...string) ([]byte, error) {
				called = true
				return []byte(data), nil
			}, rendererConfig{})
			req := httptest.NewRequest("GET", "http://localhost/api/editions", nil)
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != tc.want || called != (tc.want == http.StatusOK) {
				t.Fatalf("status=%d want=%d catalogCalled=%t body=%s", res.Code, tc.want, called, res.Body)
			}
			if called && (res.Body.String() != data || res.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected catalog response: %s", res.Result().Status)
			}
		})
	}
}

func TestProofDownloadRequiresScopeAndPublishesOnlyCompleteWorkerOutput(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, token, format string
		corrupt             bool
		want                int
	}{
		{name: "anonymous", format: "pdf", want: http.StatusUnauthorized},
		{name: "unknown format", token: "fixture", format: "html", want: http.StatusNotFound},
		{name: "worker rejects altered proof", token: "fixture", format: "epub", corrupt: true, want: http.StatusNotFound},
		{name: "publisher receipt conflict", token: "fixture", format: "publisher-packet", corrupt: true, want: http.StatusConflict},
		{name: "anonymous reader sample", format: "reader-sample", want: http.StatusUnauthorized},
		{name: "reader sample receipt conflict", token: "fixture", format: "reader-sample", corrupt: true, want: http.StatusConflict},
		{name: "verified reader sample", token: "fixture", format: "reader-sample", want: http.StatusOK},
		{name: "verified proof", token: "fixture", format: "pdf", want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			cfg := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read"),
			}}
			handler := reviewHandler(cfg, func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
				called = true
				if len(args) != 4 || args[0] != "download" || args[1] != id || args[2] != tc.format {
					t.Fatalf("unexpected worker args %q", args)
				}
				if tc.corrupt {
					if tc.format == "publisher-packet" || tc.format == "reader-sample" {
						return nil, exec.Command("python3", "-c", "raise SystemExit(3)").Run()
					}
					return nil, errors.New("fixture rejected")
				}
				return nil, os.WriteFile(args[3], []byte("fixture proof"), 0600)
			}, rendererConfig{})
			req := httptest.NewRequest("GET", "http://localhost/api/editions/"+id+"/proof/"+tc.format, nil)
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != tc.want || called != (tc.want == http.StatusOK || tc.corrupt) {
				t.Fatalf("status=%d want=%d workerCalled=%t body=%s", res.Code, tc.want, called, res.Body)
			}
			if tc.want == http.StatusConflict && !strings.Contains(res.Body.String(), "receipt") {
				t.Fatalf("missing publisher conflict guidance: %s", res.Body)
			}
			if tc.want == http.StatusOK && (res.Body.String() != "fixture proof" || res.Header().Get("Content-Type") != "application/pdf" || res.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected proof %s or headers %v", res.Body, res.Header())
			}
		})
	}
}

func TestReviewNoteWriteChecksOperationAndPassesTextAsInput(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, scope, media, body string
		want                     int
	}{
		{"read scope", "book-studio:read", "application/json", `{"page":22,"text":"Check color."}`, 403},
		{"wrong media type", "book-studio:write", "text/plain", `{"page":22,"text":"Check color."}`, 415},
		{"unknown fields", "book-studio:write", "application/json", `{"page":22,"text":"Check color.","actor":"other"}`, 400},
		{"second payload", "book-studio:write", "application/json", `{"page":22,"text":"Check color."}{}`, 400},
		{"valid note", "book-studio:write", "application/json", `{"page":22,"text":"Check color."}`, 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			config := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", tc.scope),
			}}
			handler := reviewHandler(config, func(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
				called = true
				body, err := io.ReadAll(input)
				if err != nil || string(body) != "Check color." || strings.Join(args, " ") != "add "+id+" --page 22 --stdin" {
					t.Fatalf("worker args=%q input=%q error=%v", args, body, err)
				}
				return []byte(`{"id":"saved","page":22}`), nil
			}, rendererConfig{})
			req := httptest.NewRequest("POST", "http://localhost/api/editions/"+id+"/notes", strings.NewReader(tc.body))
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Vrooli-Local-Session", "fixture")
			req.Header.Set("Content-Type", tc.media)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.want || called != (tc.want == 201) {
				t.Fatalf("status=%d want=%d workerCalled=%t body=%s", response.Code, tc.want, called, response.Body)
			}
		})
	}
}

func TestPreflightRequiresWriteAndResolvesOnlyRetainedPDFHash(t *testing.T) {
	id, hash := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, token, scope, body string
		want                     int
	}{
		{"anonymous", "", "book-studio:write", `{"edition_id":"` + id + `"}`, http.StatusUnauthorized},
		{"read only", "fixture", "book-studio:read", `{"edition_id":"` + id + `"}`, http.StatusForbidden},
		{"direct edition", "fixture", "book-studio:write", `{"edition_id":"` + id + `"}`, http.StatusOK},
		{"retained PDF", "fixture", "book-studio:write", `{"pdf_sha256":"` + hash + `"}`, http.StatusOK},
		{"ambiguous body", "fixture", "book-studio:write", `{"edition_id":"` + id + `","pdf_sha256":"` + hash + `"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			config := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", tc.scope),
			}}
			handler := reviewHandler(config, func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
				calls++
				if tc.name == "retained PDF" && calls == 1 && strings.Join(args, " ") == "resolve-pdf "+hash {
					return []byte(`{"edition_id":"` + id + `"}`), nil
				}
				if strings.Join(args, " ") != "preflight "+id {
					t.Fatalf("worker args=%q", args)
				}
				return []byte(`{"edition_id":"` + id + `","findings":[],"saved":[]}`), nil
			}, rendererConfig{})
			request := httptest.NewRequest("POST", "/api/preflight", strings.NewReader(tc.body))
			request.RemoteAddr = "127.0.0.1:12345"
			request.Header.Set("X-Vrooli-Local-Session", tc.token)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			wantCalls := 0
			if tc.want == http.StatusOK {
				wantCalls = 1
				if tc.name == "retained PDF" {
					wantCalls = 2
				}
			}
			if response.Code != tc.want || calls != wantCalls {
				t.Fatalf("status=%d want=%d workerCalls=%d want=%d body=%s", response.Code, tc.want, calls, wantCalls, response.Body)
			}
		})
	}
}

func TestPreflightRetainedEditionAuthorizedRoundTrip(t *testing.T) {
	source := os.Getenv("BOOK_STUDIO_PREFLIGHT_EDITION_DIR")
	if source == "" {
		t.Skip("set BOOK_STUDIO_PREFLIGHT_EDITION_DIR to a retained edition directory")
	}
	identity := filepath.Base(source)
	if !editionID.MatchString(identity) {
		t.Fatalf("edition directory must be named by its manifest hash: %s", source)
	}
	store := t.TempDir()
	destination := filepath.Join(store, identity)
	if err := filepath.WalkDir(source, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil || relative == "." {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		return os.Link(path, target)
	}); err != nil {
		t.Fatal(err)
	}
	config := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read", "book-studio:write"),
	}}
	renderer := rendererFromEnv()
	handler := reviewHandler(config, pythonReviewWorker(store, renderer), renderer)
	request := func(method, path, payload string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Vrooli-Local-Session", "fixture")
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	if response := request("POST", "/api/editions/"+identity+"/notes", `{"page":1,"text":"Human review note"}`); response.Code != http.StatusCreated {
		t.Fatalf("save human anchor: status=%d body=%s", response.Code, response.Body)
	}
	preflightPayload := `{"edition_id":"` + identity + `"}`
	first := request("POST", "/api/preflight", preflightPayload)
	if first.Code != http.StatusOK {
		t.Fatalf("preflight: status=%d body=%s", first.Code, first.Body)
	}
	var receipt struct {
		Findings []map[string]any `json:"findings"`
		Saved    []map[string]any `json:"saved"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"No bleed", "Fallback fonts:", "Art area share:"} {
		found := false
		for _, finding := range receipt.Findings {
			if strings.Contains(finding["text"].(string), text) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("preflight missing %q finding: %v", text, receipt.Findings)
		}
	}
	coveredArt := false
	counts := map[string]int{}
	samples := map[string]string{}
	for _, finding := range receipt.Findings {
		rule, text := finding["rule_id"].(string), finding["text"].(string)
		counts[rule]++
		if rule == "art-area-share" && !strings.Contains(text, "0.0%") {
			coveredArt = true
		}
		if _, exists := samples[rule]; !exists || (rule == "art-area-share" && strings.Contains(samples[rule], "0.0%")) {
			samples[rule] = text
		}
	}
	if !coveredArt {
		t.Fatalf("retained picture book reports no image coverage: %v", samples)
	}
	t.Logf("edition=%s findings=%v samples=%v saved_machine_notes=%d", identity, counts, samples, len(receipt.Saved))
	listing := request("GET", "/api/editions/"+identity+"/notes", "")
	if listing.Code != http.StatusOK {
		t.Fatalf("list review notes: status=%d body=%s", listing.Code, listing.Body)
	}
	var notes []map[string]any
	if err := json.Unmarshal(listing.Body.Bytes(), &notes); err != nil {
		t.Fatal(err)
	}
	human, machine := false, false
	for _, note := range notes {
		human = human || note["text"] == "Human review note"
		machine = machine || note["kind"] == "machine"
	}
	if !human || !machine || len(receipt.Saved) == 0 {
		t.Fatalf("human/machine anchored notes missing: %v", notes)
	}
	second := request("POST", "/api/preflight", preflightPayload)
	if second.Code != http.StatusOK {
		t.Fatalf("repeat preflight: status=%d body=%s", second.Code, second.Body)
	}
	if err := json.Unmarshal(second.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if len(receipt.Saved) != 0 {
		t.Fatalf("repeat preflight duplicated machine notes: %v", receipt.Saved)
	}
}

func TestPDFIntakeRequiresExactHashGrant(t *testing.T) {
	pdf := []byte("%PDF-intake-fixture")
	sha := fmt.Sprintf("%x", sha256.Sum256(pdf))
	encoded := base64.StdEncoding.EncodeToString(pdf)
	for _, tc := range []struct {
		name, target, scope string
		principal           bool
		want                int
	}{
		{name: "anonymous", want: http.StatusUnauthorized},
		{name: "read only", target: pdfIntakeTarget(sha), scope: "book-studio:read", principal: true, want: http.StatusForbidden},
		{name: "wrong PDF grant", target: pdfIntakeTarget(strings.Repeat("b", 64)), scope: "book-studio:write", principal: true, want: http.StatusForbidden},
		{name: "exact PDF grant", target: pdfIntakeTarget(sha), scope: "book-studio:write", principal: true, want: http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			worker := func(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
				called = true
				body, err := io.ReadAll(input)
				if err != nil || string(body) != string(pdf) || strings.Join(args, " ") != "intake-pdf "+sha {
					t.Fatalf("worker args=%q body=%q error=%v", args, body, err)
				}
				return []byte(`{"edition_id":"` + strings.Repeat("a", 64) + `"}`), nil
			}
			handler := reviewHandler(authn.Config{}, worker, rendererConfig{})
			payload, err := json.Marshal(map[string]string{"pdf_sha256": sha, "pdf_base64": encoded})
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "/api/editions/intake-pdf", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			req.RemoteAddr = "127.0.0.1:12345"
			if tc.principal {
				grant := &identity.OperationGrant{ID: "intake-fixture", Approver: "owner",
					Operations: []string{fixedPDFIntakeOperation}, Targets: []string{tc.target}, ExpiresAt: time.Now().Add(time.Hour)}
				principal := identity.Principal{Kind: identity.ActorAgent, Subject: "book-intake-run", Owner: "owner",
					Verified: true, Scopes: []string{tc.scope}, Grant: grant}
				req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.want || called != (tc.want == http.StatusCreated) {
				t.Fatalf("status=%d want=%d workerCalled=%t body=%s", response.Code, tc.want, called, response.Body)
			}
		})
	}
}

func TestAuthorizedPDFIntakeRoundTrip(t *testing.T) {
	path := os.Getenv("BOOK_STUDIO_PDF_INTAKE_PATH")
	if path == "" {
		t.Skip("set BOOK_STUDIO_PDF_INTAKE_PATH to the Dec 2 proving-ground PDF")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > maxFixedPDFIntakeBytes {
		t.Fatalf("fixture exceeds intake cap: %d bytes", len(raw))
	}
	pdfHash := fmt.Sprintf("%x", sha256.Sum256(raw))
	store := t.TempDir()
	renderer := rendererFromEnv()
	actualWorker := pythonReviewWorker(store, renderer)
	var workerErr error
	handler := reviewHandler(authn.Config{}, func(ctx context.Context, input io.Reader, args ...string) ([]byte, error) {
		data, err := actualWorker(ctx, input, args...)
		workerErr = err
		return data, err
	}, renderer)
	call := func(method, route string, body io.Reader, principal identity.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, route, body)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("Content-Type", "application/json")
		if principal.Kind != "" {
			req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	grant := func(id, operation, target string) identity.Principal {
		return identity.Principal{Kind: identity.ActorAgent, Subject: "book-pdf-review", Owner: "owner", Verified: true,
			Scopes: []string{"book-studio:read", "book-studio:write"},
			Grant: &identity.OperationGrant{ID: id, Approver: "owner", Operations: []string{operation},
				Targets: []string{target}, ExpiresAt: time.Now().Add(time.Hour)}}
	}
	unauthorizedPayload, _ := json.Marshal(map[string]string{"pdf_sha256": pdfHash,
		"pdf_base64": base64.StdEncoding.EncodeToString(raw)})
	unauthorized := call("POST", "/api/editions/intake-pdf", bytes.NewReader(unauthorizedPayload), identity.Principal{})
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized intake status=%d body=%s", unauthorized.Code, unauthorized.Body)
	}
	intakePrincipal := grant("pdf-intake", fixedPDFIntakeOperation, pdfIntakeTarget(pdfHash))
	intake := call("POST", "/api/editions/intake-pdf", bytes.NewReader(unauthorizedPayload), intakePrincipal)
	if intake.Code != http.StatusCreated {
		t.Fatalf("authorized intake status=%d body=%s", intake.Code, intake.Body)
	}
	var receipt struct {
		EditionID   string `json:"edition_id"`
		Pages       int    `json:"pages"`
		PDFSHA      string `json:"pdf_sha256"`
		AnchorModel string `json:"anchor_model"`
	}
	if err := json.Unmarshal(intake.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if !editionID.MatchString(receipt.EditionID) || receipt.Pages != 34 || receipt.PDFSHA != pdfHash || receipt.AnchorModel != "pdf-page-only" {
		t.Fatalf("unexpected intake receipt: %+v", receipt)
	}
	catalog := call("GET", "/api/editions", nil, intakePrincipal)
	var editions []struct {
		ID            string `json:"edition_id"`
		Title         string `json:"title"`
		EPUBAvailable bool   `json:"epub_available"`
	}
	if catalog.Code != http.StatusOK || json.Unmarshal(catalog.Body.Bytes(), &editions) != nil {
		t.Fatalf("imported edition missing from review catalog: status=%d body=%s", catalog.Code, catalog.Body)
	}
	listed := false
	for _, edition := range editions {
		if edition.ID == receipt.EditionID {
			listed = edition.Title == "A Place Out of the Rain" && !edition.EPUBAvailable
		}
	}
	if !listed {
		t.Fatalf("PDF-only edition title/EPUB availability incorrect: %v", editions)
	}
	viewer := grant("edition-review", "book-studio.notes.add", retainedEditionTarget(receipt.EditionID))
	viewer.Grant.Operations = append(viewer.Grant.Operations, "book-studio.preflight.run")
	anchors := call("GET", "/api/editions/"+receipt.EditionID+"/anchors", nil, viewer)
	var pageAnchors []struct {
		Page     int   `json:"page"`
		PDFPages []int `json:"pdf_pages"`
		Blocks   []any `json:"blocks"`
	}
	if anchors.Code != http.StatusOK || json.Unmarshal(anchors.Body.Bytes(), &pageAnchors) != nil || len(pageAnchors) != 34 {
		t.Fatalf("page-only anchors unavailable or imply panels: status=%d body=%s", anchors.Code, anchors.Body)
	}
	for index, anchor := range pageAnchors {
		if anchor.Page != index+1 || len(anchor.PDFPages) != 1 || anchor.PDFPages[0] != index+1 || len(anchor.Blocks) != 0 {
			t.Fatalf("invalid page-only anchor %d: %+v", index+1, anchor)
		}
	}
	human := call("POST", "/api/editions/"+receipt.EditionID+"/notes", strings.NewReader(`{"page":1,"text":"Human review note"}`), viewer)
	if human.Code != http.StatusCreated {
		t.Fatalf("human note status=%d body=%s", human.Code, human.Body)
	}
	preflightPayload := strings.NewReader(`{"pdf_sha256":"` + pdfHash + `"}`)
	first := call("POST", "/api/preflight", preflightPayload, viewer)
	if first.Code != http.StatusOK {
		var stderr string
		if exit, ok := workerErr.(*exec.ExitError); ok {
			stderr = string(exit.Stderr)
		}
		t.Fatalf("preflight status=%d worker_error=%v worker_stderr=%s body=%s", first.Code, workerErr, stderr, first.Body)
	}
	var result struct {
		Findings []map[string]any `json:"findings"`
		Saved    []map[string]any `json:"saved"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"No bleed", "Fallback fonts:", "Art area share:"} {
		found := false
		for _, finding := range result.Findings {
			if strings.Contains(finding["text"].(string), required) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %q finding: %v", required, result.Findings)
		}
	}
	outsideArt := false
	counts, samples := map[string]int{}, map[string]string{}
	for _, finding := range result.Findings {
		rule, text := finding["rule_id"].(string), finding["text"].(string)
		counts[rule]++
		if rule == "art-bounds" {
			outsideArt = true
		}
		if _, exists := samples[rule]; !exists || (rule == "art-area-share" && strings.Contains(samples[rule], "0.0%") && !strings.Contains(text, "0.0%")) {
			samples[rule] = text
		}
	}
	if !outsideArt {
		t.Fatalf("preflight did not report the retained PDF's out-of-bounds art: %v", counts)
	}
	listing := call("GET", "/api/editions/"+receipt.EditionID+"/notes", nil, viewer)
	if listing.Code != http.StatusOK {
		t.Fatalf("notes listing status=%d body=%s", listing.Code, listing.Body)
	}
	var notes []map[string]any
	if err := json.Unmarshal(listing.Body.Bytes(), &notes); err != nil {
		t.Fatal(err)
	}
	humanFound, machineFound := false, false
	for _, note := range notes {
		humanFound = humanFound || note["text"] == "Human review note"
		machineFound = machineFound || note["kind"] == "machine"
	}
	if !humanFound || !machineFound {
		t.Fatalf("human and machine notes did not coexist: %v", notes)
	}
	second := call("POST", "/api/preflight", strings.NewReader(`{"pdf_sha256":"`+pdfHash+`"}`), viewer)
	if second.Code != http.StatusOK {
		t.Fatalf("repeat preflight status=%d body=%s", second.Code, second.Body)
	}
	if err := json.Unmarshal(second.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Saved) != 0 {
		t.Fatalf("repeat intake preflight duplicated notes: %d", len(result.Saved))
	}
	if sha256.Sum256(raw) != sha256.Sum256(mustReadPDF(t, store, receipt.EditionID)) {
		t.Fatal("retained PDF hash changed during intake")
	}
	t.Logf("edition=%s source_sha256=%s pages=%d page_anchors=%d panels=0 findings=%v samples=%v machine_notes=%d preflight_repeat_saved=%d", receipt.EditionID, pdfHash, receipt.Pages, receipt.Pages, counts, samples, len(notes)-1, len(result.Saved))
}

func mustReadPDF(t *testing.T, store, id string) []byte {
	t.Helper()
	file, err := os.ReadFile(filepath.Join(store, id, "read-aloud-review.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestPromoteEditionRequiresWriteAndExactBase(t *testing.T) {
	base, candidate := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, token, scope, base string
		want                     int
	}{
		{"anonymous", "", "book-studio:write", base, 401},
		{"read only", "fixture", "book-studio:read", base, 403},
		{"same edition", "fixture", "book-studio:write", candidate, 400},
		{"valid", "fixture", "book-studio:write", base, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			config := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read", tc.scope),
			}}
			handler := reviewHandler(config, func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
				called = true
				if strings.Join(args, " ") != "promote "+base+" "+candidate {
					t.Fatalf("worker args=%q", args)
				}
				return []byte(`{"selected_edition_id":"` + candidate + `"}`), nil
			}, rendererConfig{})
			req := httptest.NewRequest("POST", "/api/editions/"+candidate+"/promote",
				strings.NewReader(`{"base_edition_id":"`+tc.base+`"}`))
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.want || called != (tc.want == 200) {
				t.Fatalf("status=%d want=%d workerCalled=%t body=%s", response.Code, tc.want, called, response.Body)
			}
		})
	}
}

func TestRetainedEditionRebuildAuthorizationAndPathBoundary(t *testing.T) {
	id := strings.Repeat("a", 64)
	digest := strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, token, scope, body, query string
		want                            int
	}{
		{name: "anonymous", scope: "book-studio:write", want: http.StatusUnauthorized},
		{name: "read scope", token: "fixture", scope: "book-studio:read", want: http.StatusForbidden},
		{name: "caller path rejected", token: "fixture", scope: "book-studio:write", body: `{"output_dir":"/tmp/elsewhere"}`, want: http.StatusBadRequest},
		{name: "caller query path rejected", token: "fixture", scope: "book-studio:write", query: "?output_dir=%2Ftmp%2Felsewhere", want: http.StatusBadRequest},
		{name: "write scope", token: "fixture", scope: "book-studio:write", want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			config := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", tc.scope),
			}}
			handler := reviewHandler(config, func(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
				called = true
				if input != nil || strings.Join(args, " ") != "rebuild-retained "+id {
					t.Fatalf("worker args=%q input=%v", args, input)
				}
				return []byte(`{"edition_id":"` + id + `","sha256":"` + digest + `"}`), nil
			}, rendererConfig{})
			server := httptest.NewServer(handler)
			defer server.Close()
			req, err := http.NewRequest("POST", server.URL+"/api/editions/"+id+"/rebuild"+tc.query, strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
			response, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			responseBody, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			wantWorker := tc.want == http.StatusOK
			if response.StatusCode != tc.want || called != wantWorker {
				t.Fatalf("status=%d want=%d workerCalled=%t wantWorker=%t body=%s", response.StatusCode, tc.want, called, wantWorker, responseBody)
			}
			if wantWorker && (string(responseBody) != `{"edition_id":"`+id+`","sha256":"`+digest+`"}`+"\n" || response.Header.Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected rebuild receipt or cache policy: %s %v", responseBody, response.Header)
			}
		})
	}
}

func TestRetainedEditionRebuildAgentGrantIsEditionScoped(t *testing.T) {
	id := strings.Repeat("a", 64)
	digest := strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, target string
		want         int
	}{
		{name: "exact edition", target: id, want: http.StatusOK},
		{name: "other edition", target: strings.Repeat("c", 64), want: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			grant := &identity.OperationGrant{
				ID: "rebuild-fixture", Approver: "owner",
				Operations: []string{retainedRebuildOperation}, Targets: []string{retainedEditionTarget(tc.target)},
				ExpiresAt: time.Now().Add(time.Hour),
			}
			principal := identity.Principal{
				Kind: identity.ActorAgent, Subject: "book-rebuild-run", Owner: "owner",
				Verified: true, Scopes: []string{"book-studio:write"}, Grant: grant,
			}
			req := httptest.NewRequest("POST", "/api/editions/"+id+"/rebuild", nil)
			req.SetPathValue("edition", id)
			req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
			handler := retainedRebuildHandler(func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
				called = true
				return []byte(`{"edition_id":"` + id + `","sha256":"` + digest + `"}`), nil
			})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.want || called != (tc.want == http.StatusOK) {
				t.Fatalf("status=%d want=%d workerCalled=%t body=%s", response.Code, tc.want, called, response.Body)
			}
		})
	}
}

func TestRevisionBuildCanReturnAfterOrdinaryWriteDeadline(t *testing.T) {
	dir := t.TempDir()
	jar := filepath.Join(dir, "epubcheck.jar")
	for _, path := range []string{jar, filepath.Join(dir, "import_edition.py"),
		filepath.Join(dir, "page_map.py"), filepath.Join(dir, "pdf_page_map.py")} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	config := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read", "book-studio:write"),
	}}
	handler := reviewHandler(config, func(ctx context.Context, _ io.Reader, _ ...string) ([]byte, error) {
		timer := time.NewTimer(150 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-timer.C:
			return []byte(`{"edition_id":"built"}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, rendererConfig{Directory: dir, EPUBCheck: jar})
	server := httptest.NewUnstartedServer(handler)
	server.Config.WriteTimeout = 50 * time.Millisecond
	server.Start()
	defer server.Close()
	path := "/api/editions/" + strings.Repeat("a", 64) + "/notes/" + strings.Repeat("b", 32) + "/build"
	req, err := http.NewRequest("POST", server.URL+path,
		strings.NewReader(`{"replacement":"New copy","version":"1.2.3"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Vrooli-Local-Session", "fixture")
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 201 || string(body) != `{"edition_id":"built"}` {
		t.Fatalf("lost build receipt: status=%d body=%s error=%v", res.StatusCode, body, err)
	}
}
