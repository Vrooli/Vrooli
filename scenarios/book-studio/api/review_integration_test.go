package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
)

// [REQ:BOOK-P0-001] [REQ:BOOK-P0-002] Isolated HTTP replay on the actual proof pair.
// [REQ:BOOK-P1-001] The optional renderer replay builds and promotes from a retained note.
func TestRetainedEditionsOverAuthenticatedHTTP(t *testing.T) {
	root := os.Getenv("BOOK_STUDIO_FIXTURES")
	if root == "" {
		t.Skip("set BOOK_STUDIO_FIXTURES to the private run with studio-intake-fixtures.json")
	}
	raw, err := os.ReadFile(filepath.Join(root, "studio-intake-fixtures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var inventory struct {
		Fixtures []struct {
			Kind     string `json:"kind"`
			Manifest string `json:"manifest"`
			ID       string `json:"manifest_sha256"`
		}
	}
	if err := json.Unmarshal(raw, &inventory); err != nil || len(inventory.Fixtures) != 2 {
		t.Fatalf("expected two exact fixtures: %v", err)
	}
	store := t.TempDir()
	for _, fixture := range inventory.Fixtures {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		command := exec.CommandContext(ctx, "uv", "run", "--no-project", "python", "-m", "book_studio.editions",
			filepath.Join(root, fixture.Manifest), "--sha256", fixture.ID, "--store-dir", store)
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		output, err := command.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("import %s: %v: %s", fixture.Kind, err, output)
		}
		if fixture.Kind == "editable" {
			command = exec.Command("uv", "run", "--no-project", "python", "-m", "book_studio.selection",
				"--store-dir", store, "begin", fixture.ID)
			command.Env = append(os.Environ(), "PYTHONPATH=src")
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("select %s: %v: %s", fixture.Kind, err, output)
			}
		}
	}
	importExtra := func(manifest string) string {
		if manifest == "" {
			return ""
		}
		raw, err := os.ReadFile(manifest)
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("%x", sha256.Sum256(raw))
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		command := exec.CommandContext(ctx, "uv", "run", "--no-project", "python", "-m", "book_studio.editions",
			manifest, "--sha256", id, "--store-dir", store)
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		output, err := command.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("import extra proof: %v: %s", err, output)
		}
		return id
	}
	revisionID := importExtra(os.Getenv("BOOK_STUDIO_REVISION_MANIFEST"))
	comicID := importExtra(os.Getenv("BOOK_STUDIO_COMIC_MANIFEST"))
	longBookID := importExtra(os.Getenv("BOOK_STUDIO_LONG_BOOK_MANIFEST"))
	publisherID := importExtra(os.Getenv("BOOK_STUDIO_PUBLISHER_MANIFEST"))
	printPageID := importExtra(os.Getenv("BOOK_STUDIO_PRINT_PAGE_MANIFEST"))
	fixedBase, fixedCandidate := "", ""
	if directory := os.Getenv("BOOK_STUDIO_FIXED_COPY_ROOT"); directory != "" {
		fixedBase = importExtra(filepath.Join(directory, "studio-review-handoff.json"))
		manifest := filepath.Join(directory, "page-07-copy-candidate", "studio-review-handoff.json")
		raw, err := os.ReadFile(manifest)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		command := exec.CommandContext(ctx, "python3", "-m", "book_studio.intake_fixed_copy",
			manifest, "--sha256", fmt.Sprintf("%x", sha256.Sum256(raw)), "--base", fixedBase, "--store-dir", store)
		command.Env = append(os.Environ(), "PYTHONPATH=src")
		output, err := command.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("import fixed copy: %v: %s", err, output)
		}
		var result struct {
			ID string `json:"edition_id"`
		}
		if err := json.Unmarshal(output, &result); err != nil || !editionID.MatchString(result.ID) {
			t.Fatalf("invalid fixed copy receipt: %s", output)
		}
		fixedCandidate = result.ID
	}

	auth := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("isolated-review-fixture", "book-studio:read", "book-studio:write"),
	}}
	start := func(store string) *httptest.Server {
		renderer := rendererFromEnv()
		handler := reviewHandler(auth, pythonReviewWorker(store, renderer), renderer)
		if dist := os.Getenv("BOOK_STUDIO_BROWSER_DIST"); dist != "" {
			mux := http.NewServeMux()
			mux.Handle("/api/", handler)
			mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"status":"healthy"}`)
			})
			mux.Handle("/", http.FileServer(http.Dir(dist)))
			handler = mux
		}
		return httptest.NewServer(handler)
	}
	first := start(store)
	t.Cleanup(first.Close)
	request := func(host *httptest.Server, method, path string, body []byte, status int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, host.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Vrooli-Local-Session", "isolated-review-fixture")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := host.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s %s: status %d, want %d, error %v", method, path, res.StatusCode, status, err)
		}
		return data
	}
	expectedIDs := make(map[string]bool)
	for _, fixture := range inventory.Fixtures {
		expectedIDs[fixture.ID] = true
	}
	for _, id := range []string{revisionID, comicID, fixedBase, fixedCandidate, longBookID, publisherID, printPageID} {
		if id != "" {
			expectedIDs[id] = true
		}
	}
	expectedCount := len(expectedIDs)
	var listed []struct {
		ID       string `json:"edition_id"`
		Kind     string `json:"kind"`
		Selected bool   `json:"selected"`
	}
	if err := json.Unmarshal(request(first, "GET", "/api/editions", nil, 200), &listed); err != nil || len(listed) != expectedCount {
		t.Fatalf("expected %d authorized catalog entries, got %d: %v", expectedCount, len(listed), err)
	}
	for _, item := range listed {
		if !expectedIDs[item.ID] {
			t.Fatalf("unexpected or duplicate catalog edition %s", item.ID)
		}
		delete(expectedIDs, item.ID)
		expectedSelected := false
		for _, fixture := range inventory.Fixtures {
			if fixture.ID == item.ID && fixture.Kind == "editable" {
				expectedSelected = true
			}
		}
		if item.Selected != expectedSelected {
			t.Fatalf("unexpected selection for %s: %t", item.ID, item.Selected)
		}
	}
	if revisionID != "" {
		for _, fixture := range inventory.Fixtures {
			if fixture.Kind == "editable" {
				payload := []byte(fmt.Sprintf(`{"base_edition_id":%q}`, fixture.ID))
				// The private proof's originating note is absent from this isolated store.
				request(first, "POST", "/api/editions/"+revisionID+"/promote", payload, 422)
			}
		}
	}
	saved := map[string]json.RawMessage{}
	for _, fixture := range inventory.Fixtures {
		prefix := "/api/editions/" + fixture.ID
		var anchors []struct {
			Page     int   `json:"page"`
			PDFPages []int `json:"pdf_pages"`
			Blocks   []struct {
				ID string `json:"id"`
			} `json:"blocks"`
		}
		if err := json.Unmarshal(request(first, "GET", prefix+"/anchors", nil, 200), &anchors); err != nil {
			t.Fatal(err)
		}
		body := []byte(`{"page":22,"text":"Picture-book proof note."}`)
		if fixture.Kind == "editable" {
			if len(anchors) == 0 || len(anchors[0].Blocks) == 0 ||
				anchors[0].Blocks[0].ID != "frontmatter/sheet-001/block-01" ||
				len(anchors[0].PDFPages) != 1 || anchors[0].PDFPages[0] != 1 {
				t.Fatal("planner opener must map its first block to PDF page one")
			}
			body = []byte(`{"page":1,"block_id":"frontmatter/sheet-001/block-01","text":"Planner proof note."}`)
		} else if len(anchors) != 32 || anchors[21].Page != 22 ||
			len(anchors[21].PDFPages) != 1 || anchors[21].PDFPages[0] != 22 {
			t.Fatal("picture-book anchors must include the exact 32 pages")
		}
		path := prefix + "/notes"
		request(first, "POST", path, []byte(`{"page":999,"text":"Invalid page"}`), 422)
		saved[fixture.ID] = bytes.TrimSpace(request(first, "POST", path, body, 201))
	}
	first.Close()
	second := start(store)
	defer second.Close()
	for _, fixture := range inventory.Fixtures {
		prefix := "/api/editions/" + fixture.ID
		var history []json.RawMessage
		if err := json.Unmarshal(request(second, "GET", prefix+"/notes", nil, 200), &history); err != nil ||
			len(history) != 1 || !bytes.Equal(history[0], saved[fixture.ID]) {
			t.Fatalf("%s: note changed or leaked across editions after restart: %v", fixture.Kind, err)
		}
		stem := "read-aloud-review"
		if fixture.Kind == "editable" {
			stem = "interior"
		}
		for _, format := range []string{"pdf", "epub"} {
			filename := stem + "." + format
			source, err := os.ReadFile(filepath.Join(root, filepath.Dir(fixture.Manifest), filename))
			if err != nil {
				t.Fatal(err)
			}
			path := prefix + "/proof/" + format
			got := sha256.Sum256(request(second, "GET", path, nil, 200))
			if expected := sha256.Sum256(source); got != expected {
				t.Fatalf("%s: got %x, want %x", filename, got, expected)
			}
		}
	}
	if executable := os.Getenv("BOOK_STUDIO_CLI"); executable != "" {
		if publisherID != "" {
			replayCLIPublisherDownload(t, executable, second.URL, publisherID, store)
		}
		if !rendererFromEnv().ready() {
			t.Fatal("the real CLI build replay requires a configured renderer")
		}
		cliStore, cliServer := store, second
		if os.Getenv("BOOK_STUDIO_BROWSER_DIST") != "" {
			cliStore = t.TempDir()
			if err := os.CopyFS(cliStore, os.DirFS(store)); err != nil {
				t.Fatal(err)
			}
			cliServer = start(cliStore)
			defer cliServer.Close()
		}
		for _, fixture := range inventory.Fixtures {
			if fixture.Kind == "editable" {
				replayCLIRevision(t, executable, cliServer.URL, fixture.ID, cliStore)
			}
		}
	}
	if os.Getenv("BOOK_STUDIO_BROWSER_DIST") != "" {
		originNote := os.Getenv("BOOK_STUDIO_REVISION_NOTE")
		if originNote != "" {
			raw, err := os.ReadFile(originNote)
			if err != nil {
				t.Fatal(err)
			}
			var note struct {
				ID      string `json:"id"`
				Edition string `json:"edition_id"`
			}
			err = json.Unmarshal(raw, &note)
			_, hexErr := hex.DecodeString(note.ID)
			if err != nil || hexErr != nil || len(note.ID) != 32 || !editionID.MatchString(note.Edition) || revisionID == "" {
				t.Fatal("expected a retained revision and its originating note")
			}
			directory := filepath.Join(store, ".review-notes", note.Edition)
			if err := os.MkdirAll(directory, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, note.ID+".json"), raw, 0600); err != nil {
				t.Fatal(err)
			}

		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, "python3", "tests/browser_review.py", second.URL, root, revisionID, comicID, fixedBase, fixedCandidate, longBookID, publisherID, fmt.Sprint(originNote != ""),
			fmt.Sprint(os.Getenv("BOOK_STUDIO_RENDERER_DIR") != "" && os.Getenv("BOOK_STUDIO_EPUBCHECK_JAR") != ""))
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("browser replay: %v\n%s", err, output)
		}
		t.Logf("%s", output)
	}
	for _, fixture := range inventory.Fixtures {
		stem := "read-aloud-review"
		if fixture.Kind == "editable" {
			stem = "interior"
		}
		for _, format := range []string{"pdf", "epub"} {
			filename := stem + "." + format
			if err := os.WriteFile(filepath.Join(store, fixture.ID, filename), []byte("altered"), 0600); err != nil {
				t.Fatal(err)
			}
			path := "/api/editions/" + fixture.ID + "/proof/" + format
			if body := request(second, "GET", path, nil, 404); bytes.Contains(body, []byte("altered")) {
				t.Fatalf("altered bytes exposed at %s", path)
			}
		}
	}
}

func replayCLIRevision(t *testing.T, executable, apiURL, base, store string) {
	t.Helper()
	invoke := func(args ...string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, executable, append([]string{"--api-base", apiURL, "editions"}, args...)...)
		command.Env = append(os.Environ(), "BOOK_STUDIO_API_TOKEN=isolated-review-fixture", "VROOLI_AGENT_IDENTITY_TOKEN=")
		return command.Output()
	}
	run := func(args ...string) []byte {
		t.Helper()
		output, err := invoke(args...)
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Fatalf("Book Studio CLI %s: %v: %s", args[0], err, exit.Stderr)
			}
			t.Fatalf("Book Studio CLI %s: %v", args[0], err)
		}
		return output
	}
	work := t.TempDir()
	textFile := filepath.Join(work, "note.txt")
	if err := os.WriteFile(textFile, []byte("Clarify the first step."), 0600); err != nil {
		t.Fatal(err)
	}
	var note struct {
		ID string `json:"id"`
	}
	output := run("add-note", base, "--page", "3", "--block", "chapter-1/section-1", "--text-file", textFile, "--json")
	if err := json.Unmarshal(output, &note); err != nil || !noteID.MatchString(note.ID) {
		t.Fatalf("unexpected note: %s (%v)", output, err)
	}
	replacement := filepath.Join(work, "replacement.txt")
	if err := os.WriteFile(replacement, []byte("Choose one holiday moment to protect this week."), 0600); err != nil {
		t.Fatal(err)
	}
	var candidate struct {
		ID      string `json:"edition_id"`
		Version string `json:"version"`
	}
	output = run("build", base, note.ID, "--version", "0.7.10", "--text-file", replacement, "--json")
	if err := json.Unmarshal(output, &candidate); err != nil || !editionID.MatchString(candidate.ID) || candidate.Version != "0.7.10" {
		t.Fatalf("unexpected candidate: %s (%v)", output, err)
	}
	retry := run("build", base, note.ID, "--version", "0.7.10", "--text-file", replacement, "--json")
	if !bytes.Equal(bytes.TrimSpace(output), bytes.TrimSpace(retry)) {
		t.Fatalf("same revision build returned another receipt: %s", retry)
	}
	otherText := filepath.Join(work, "other.txt")
	if err := os.WriteFile(otherText, []byte("Use the revised steps to plan a short visit."), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke("build", base, note.ID, "--version", "0.7.10", "--text-file", otherText); err == nil {
		t.Fatal("a different replacement reused the occupied revision version")
	}

	for _, format := range []string{"pdf", "epub"} {
		name := "interior." + format
		destination := filepath.Join(work, name)
		run("download", candidate.ID, format, destination, "--json")
		got, err := os.ReadFile(destination)
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(store, candidate.ID, name))
		if err != nil || sha256.Sum256(got) != sha256.Sum256(want) {
			t.Fatalf("CLI %s bytes differ from retained proof: %v", format, err)
		}
	}
	var catalog []struct {
		ID       string `json:"edition_id"`
		Selected bool   `json:"selected"`
	}
	if err := json.Unmarshal(run("list", "--json"), &catalog); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, edition := range catalog {
		found = found || edition.ID == candidate.ID
		if edition.Selected != (edition.ID == base) {
			t.Fatalf("unexpected edition selection after CLI build: %+v", edition)
		}
	}
	if !found {
		t.Fatal("CLI-built candidate missing from the catalog")
	}
	var changes []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(run("changes", candidate.ID, "--json"), &changes); err != nil ||
		len(changes) != 1 || changes[0].ID != "chapter-1" {
		t.Fatalf("unexpected chapter comparison: %+v (%v)", changes, err)
	}
	run("promote", candidate.ID, "--base", base, "--json")
	if err := json.Unmarshal(run("list", "--json"), &catalog); err != nil {
		t.Fatal(err)
	}
	for _, row := range catalog {
		if row.Selected != (row.ID == candidate.ID) {
			t.Fatalf("unexpected selection after CLI promotion: %+v", row)
		}
	}
	t.Logf("Installed CLI built, compared, downloaded, and explicitly promoted %s", candidate.ID)
}

func replayCLIPublisherDownload(t *testing.T, executable, apiURL, publisherID, store string) {
	t.Helper()
	destination := filepath.Join(t.TempDir(), "publisher.epub")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable, "--api-base", apiURL, "editions", "download",
		publisherID, "publisher-epub", destination, "--json")
	command.Env = append(os.Environ(), "BOOK_STUDIO_API_TOKEN=isolated-review-fixture", "VROOLI_AGENT_IDENTITY_TOKEN=")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("publisher EPUB CLI download: %v: %s", err, output)
	}
	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(store, publisherID, "publisher.epub"))
	if err != nil || sha256.Sum256(got) != sha256.Sum256(want) {
		t.Fatalf("CLI download differs from retained publisher EPUB: %v", err)
	}
	t.Logf("Installed CLI downloaded publisher EPUB %x", sha256.Sum256(got))
	sampleBytes, err := os.ReadFile(filepath.Join(store, publisherID, "reader-sample.pdf"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err == nil {
		sample := filepath.Join(filepath.Dir(destination), "reader-sample.pdf")
		command = exec.CommandContext(ctx, executable, "--api-base", apiURL, "editions", "download",
			publisherID, "reader-sample", sample, "--json")
		command.Env = append(os.Environ(), "BOOK_STUDIO_API_TOKEN=isolated-review-fixture", "VROOLI_AGENT_IDENTITY_TOKEN=")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("reader sample CLI download: %v: %s", err, output)
		}
		actual, err := os.ReadFile(sample)
		if err != nil || !bytes.Equal(actual, sampleBytes) {
			t.Fatalf("CLI reader sample differs from retained publisher sample: %v", err)
		}
		t.Logf("Installed CLI downloaded reader sample %x", sha256.Sum256(actual))
	}
	packet := filepath.Join(filepath.Dir(destination), "publisher.zip")
	command = exec.CommandContext(ctx, executable, "--api-base", apiURL, "editions", "download",
		publisherID, "publisher-packet", packet, "--json")
	command.Env = append(os.Environ(), "BOOK_STUDIO_API_TOKEN=isolated-review-fixture", "VROOLI_AGENT_IDENTITY_TOKEN=")
	output, err = command.CombinedOutput()
	if err != nil {
		t.Fatalf("publisher packet CLI download: %v: %s", err, output)
	}
	var receipt struct {
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(output, &receipt); err != nil || !editionID.MatchString(receipt.SHA256) {
		t.Fatalf("invalid publisher ZIP receipt: %s (%v)", output, err)
	}
	command = exec.CommandContext(ctx, executable, "--api-base", "http://127.0.0.1:1",
		"editions", "verify-packet", publisherID, packet, "--sha256", receipt.SHA256, "--json")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("offline publisher packet verification: %v: %s", err, output)
	}
	if path := os.Getenv("BOOK_STUDIO_PUBLISHER_ARCHIVE"); path != "" {
		expected, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		actual, err := os.ReadFile(packet)
		if err != nil || sha256.Sum256(actual) != sha256.Sum256(expected) {
			t.Fatalf("publisher ZIP HTTP download differs from the trusted offline archive: %v", err)
		}
		t.Logf("Publisher ZIP HTTP download byte-matched the trusted offline archive %s", receipt.SHA256)
	}
	t.Logf("Installed CLI verified the downloaded publisher ZIP locally")
}
