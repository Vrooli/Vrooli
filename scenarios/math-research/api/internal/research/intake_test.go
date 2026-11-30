package research

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"

	"math-research/internal/verify"
)

type researchRoundTripper func(*http.Request) (*http.Response, error)

func (f researchRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestCatalogImportPinsPreviewAndReadsOffline(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	service := newTestResearchService(t, fixtureProofChecker(), clock)
	open := `{"conjecture":[{"id":268,"statement":"<p>Conjecture</p>","status":"open","definitions":[94,22,16,64,99]},{"id":"122a","statement":"Variant"}]}`
	responses := map[string]string{
		wowiiConjectures: open,
		wowiiDefinitions: `{"definition":[{"id":61,"def":"Between centers"},{"id":16,"def":"Connected"},{"id":22,"def":"Simple"},{"id":64,"def":"Center"},{"id":94,"def":"Total domination"}]}`,
		leftToSolve + "api/problems/Erdos101.erdos_101": `{"id":"Erdos101.erdos_101","title":"Erdős Problem 101","statement":"**Published statement**","kind":"open","category":"research open","source":"Erdős Problems","ref":"https://www.erdosproblems.com/101","upstreamCommit":"fixture","skeleton":"Excluded from provenance"}`,
	}
	calls := 0
	service.catalog.client.Transport = researchRoundTripper(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.Header.Get("Accept") != "application/json" {
			t.Fatalf("unexpected catalog request %s %s (%s)", req.Method, req.URL, req.Header.Get("Accept"))
		}
		body, ok := responses[req.URL.String()]
		status := http.StatusOK
		if !ok {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})

	preview, err := service.PreviewCatalogEntry(ctx, "wowii", "268", []int32{61, 94, 61})
	if err != nil {
		t.Fatal(err)
	}
	wantDefinitions := []CatalogDefinition{
		{ID: 94, Text: "Total domination", Referenced: true},
		{ID: 22, Text: "Simple", Referenced: true},
		{ID: 16, Text: "Connected", Referenced: true},
		{ID: 64, Text: "Center", Referenced: true},
		{ID: 99, Referenced: true},
		{ID: 61, Text: "Between centers"},
	}
	if preview.Source.Statement != "<p>Conjecture</p>" || preview.Source.Status != "open" ||
		preview.Source.DefinitionsURL != wowiiDefinitions || !reflect.DeepEqual(preview.Source.Definitions, wantDefinitions) {
		t.Fatalf("preview lost source metadata: %#v", preview)
	}
	if _, err := service.GetCatalogSnapshot(ctx, preview.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("preview persisted a snapshot: %v", err)
	}
	responses[wowiiConjectures] = strings.Replace(open, `"open"`, `"solved"`, 1)
	if _, err := service.ImportCatalogEntry(ctx, "wowii", "268", []int32{61}, preview.SHA256); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("changed catalog passed digest validation: %v", err)
	}
	responses[wowiiConjectures] = open
	clock.Advance(time.Second)
	imported, err := service.ImportCatalogEntry(ctx, "wowii", "268", []int32{61}, preview.SHA256)
	if err != nil || imported.ID != preview.ID || !imported.CapturedAt.Equal(clock.Now()) {
		t.Fatalf("import did not preserve the preview identity: %#v, %v", imported, err)
	}
	clock.Advance(time.Second)
	retry, err := service.ImportCatalogEntry(ctx, "wowii", "268", []int32{61}, preview.SHA256)
	if err != nil || !reflect.DeepEqual(retry, imported) {
		t.Fatalf("import retry changed the snapshot: %#v, %v", retry, err)
	}
	callsBeforeGet := calls
	saved, err := service.GetCatalogSnapshot(ctx, imported.ID)
	if err != nil || !reflect.DeepEqual(saved, imported) || calls != callsBeforeGet {
		t.Fatalf("offline snapshot read failed: %#v, %v, %d requests", saved, err, calls-callsBeforeGet)
	}
	if _, err := service.PreviewCatalogEntry(ctx, "wowii", "268", []int32{99}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing additional definition was accepted: %v", err)
	}
	if variant, err := service.PreviewCatalogEntry(ctx, "wowii", "122a", nil); err != nil || variant.Source.ExternalID != "122a" {
		t.Fatalf("could not read string catalog ID: %#v, %v", variant, err)
	}
	const ltsID = "Erdos101.erdos_101"
	other, err := service.PreviewCatalogEntry(ctx, "left-to-solve", ltsID, nil)
	if err != nil || other.Source.Reference != "https://www.erdosproblems.com/101" || other.Source.Format != "markdown" ||
		other.Source.Statement != "**Published statement**" || other.Source.UpstreamCommit != "fixture" {
		t.Fatalf("Left to Solve preview lost source metadata: %#v, %v", other, err)
	}
	endpoint := leftToSolve + "api/problems/" + ltsID
	responses[endpoint] = strings.Replace(responses[endpoint], "Excluded from provenance", "example : True := True.intro", 1)
	imported, err = service.ImportCatalogEntry(ctx, "left-to-solve", ltsID, nil, other.SHA256)
	if err != nil || imported.SHA256 != other.SHA256 || !reflect.DeepEqual(imported.Source, other.Source) {
		t.Fatalf("external Lean skeleton changed the pinned catalog statement: %#v, %v", imported, err)
	}
}

func newTestResearchService(t *testing.T, checker Checker, clock schedule.NowSource) *Service {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "research.db"), storage.SQLiteTuning{})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), database.Config{
		Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.EnsureSchemas(t.Context(), db.Primary(), database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	return NewService(NewSQLiteRepository(db), checker, clock)
}

func fixtureProofChecker() Checker {
	return checkerFunc(func(_ context.Context, target, candidate []byte) (verify.Receipt, error) {
		verdict := "verified"
		if string(candidate) == "by sorry\n" {
			verdict = "rejected"
		}
		return verify.Receipt{
			Verdict: verdict, TargetSHA256: digest(string(target)), CandidateSHA256: digest(string(candidate)),
			LeanToolchain: "fixture-lean", MathlibCommit: strings.Repeat("a", 40), CheckerSHA256: strings.Repeat("b", 64),
			Axioms: []string{"propext"},
		}, nil
	})
}
