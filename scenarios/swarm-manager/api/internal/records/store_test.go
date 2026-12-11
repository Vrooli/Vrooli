package records

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *FileStore {
	t.Helper()
	return NewFileStore(t.TempDir())
}

func mkRecord(id, scenario string, kind RecordKind) Record {
	return Record{
		ID:        id,
		Kind:      kind,
		Scenario:  scenario,
		Trigger:   "t",
		Approach:  "a",
		Outcome:   OutcomeShipped,
		CreatedAt: time.Now().UTC(),
	}
}

func TestFileStoreCreateGet(t *testing.T) {
	s := newTestStore(t)
	r := mkRecord("rec-aaa", "audio-tools", KindFix)
	if err := s.Create(r); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := s.Get("rec-aaa")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ID != r.ID || got.Scenario != r.Scenario || got.Kind != r.Kind {
		t.Errorf("Get returned wrong record: %+v", got)
	}
}

func TestFileStoreCreateRejectsDuplicate(t *testing.T) {
	s := newTestStore(t)
	r := mkRecord("rec-dup", "x", KindFix)
	if err := s.Create(r); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := s.Create(r); err == nil {
		t.Errorf("expected duplicate Create to fail")
	}
}

func TestFileStoreCreateRejectsBadID(t *testing.T) {
	s := newTestStore(t)
	for _, bad := range []string{"", "../escape", "a/b", "has space"} {
		r := mkRecord(bad, "x", KindFix)
		if err := s.Create(r); err == nil {
			t.Errorf("Create with bad id %q should fail", bad)
		}
	}
}

func TestFileStoreListFilters(t *testing.T) {
	s := newTestStore(t)
	must := func(r Record) {
		if err := s.Create(r); err != nil {
			t.Fatalf("Create %s: %v", r.ID, err)
		}
	}
	must(mkRecord("rec-a", "alpha", KindFix))
	must(mkRecord("rec-b", "alpha", KindResearch))
	must(mkRecord("rec-c", "beta", KindFix))

	all, err := s.List(ListFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("expected 3 records, got %d", len(all))
	}

	alphaOnly, _ := s.List(ListFilter{Scenario: "alpha"})
	if len(alphaOnly) != 2 {
		t.Errorf("Scenario filter: expected 2, got %d", len(alphaOnly))
	}

	fixOnly, _ := s.List(ListFilter{Kind: KindFix})
	if len(fixOnly) != 2 {
		t.Errorf("Kind filter: expected 2, got %d", len(fixOnly))
	}
}

func TestFileStoreListHidesStubsByDefault(t *testing.T) {
	s := newTestStore(t)
	r := mkRecord("rec-stub", "x", KindFix)
	r.Stub = true
	r.Trigger = ""
	r.Approach = ""
	if err := s.Create(r); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, _ := s.List(ListFilter{})
	if len(got) != 0 {
		t.Errorf("default list should hide stubs, got %d", len(got))
	}
	withStubs, _ := s.List(ListFilter{IncludeStubs: true})
	if len(withStubs) != 1 {
		t.Errorf("IncludeStubs list: expected 1, got %d", len(withStubs))
	}
}

func TestFileStoreUpdateNarrativeFlipsStub(t *testing.T) {
	s := newTestStore(t)
	r := mkRecord("rec-fill", "x", KindFix)
	r.Stub = true
	r.Trigger = ""
	r.Approach = ""
	if err := s.Create(r); err != nil {
		t.Fatalf("Create: %v", err)
	}
	now := time.Now().UTC()
	filled, err := s.UpdateNarrative("rec-fill", Narrative{
		Trigger:  "real trigger",
		Approach: "real approach",
		Outcome:  OutcomeShipped,
	}, now)
	if err != nil {
		t.Fatalf("UpdateNarrative: %v", err)
	}
	if filled.Stub {
		t.Errorf("Stub should flip to false after fill")
	}
	if filled.NarrativeAt.IsZero() {
		t.Errorf("NarrativeAt should be set")
	}

	// Second update must be rejected.
	if _, err := s.UpdateNarrative("rec-fill", Narrative{Trigger: "x"}, now); err != ErrStubLocked {
		t.Errorf("expected ErrStubLocked on second fill, got %v", err)
	}
}

func TestFileStoreUpdateNarrativeRequiresContent(t *testing.T) {
	s := newTestStore(t)
	r := mkRecord("rec-empty", "x", KindFix)
	r.Stub = true
	r.Trigger = ""
	r.Approach = ""
	_ = s.Create(r)
	if _, err := s.UpdateNarrative("rec-empty", Narrative{}, time.Now()); err == nil {
		t.Errorf("expected empty narrative to be rejected")
	}
}

func TestFileStoreSetSupersededBy(t *testing.T) {
	s := newTestStore(t)
	if err := s.Create(mkRecord("rec-orig", "x", KindFix)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	r, err := s.SetSupersededBy("rec-orig", "rec-new")
	if err != nil {
		t.Fatalf("SetSupersededBy: %v", err)
	}
	if r.SupersededBy != "rec-new" {
		t.Errorf("SupersededBy = %q, want rec-new", r.SupersededBy)
	}
	// Re-setting with same successor is idempotent.
	if _, err := s.SetSupersededBy("rec-orig", "rec-new"); err != nil {
		t.Errorf("idempotent re-set should succeed, got %v", err)
	}
	// Re-setting with different successor is rejected.
	if _, err := s.SetSupersededBy("rec-orig", "rec-other"); err != ErrAlreadySuperseded {
		t.Errorf("expected ErrAlreadySuperseded, got %v", err)
	}
}

func TestFileStoreGetMissing(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Get("rec-nope"); err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestFileStoreRejectsScenarioPathTraversalAtStorageBoundary(t *testing.T) {
	base := t.TempDir()
	dataRoot := filepath.Join(base, "state")
	s := NewFileStore(dataRoot)

	t.Run("published create stays under records root", func(t *testing.T) {
		r := mkRecord("rec-escape", "../../escape", KindFix)
		if err := s.Create(r); err == nil {
			t.Fatal("Create accepted a scenario path that escapes the records root")
		}
		outside := filepath.Join(base, "escape", string(KindFix), r.ID+".json")
		if _, err := os.Stat(outside); !os.IsNotExist(err) {
			t.Fatalf("outside record path stat error = %v, want not-exist", err)
		}
	})

	t.Run("invalid kind cannot escape on draft publication", func(t *testing.T) {
		draft := Record{ID: "draft-kind-escape", Draft: true}
		if err := s.Create(draft); err != nil {
			t.Fatalf("Create draft: %v", err)
		}
		published := Record{ID: draft.ID, Scenario: "safe-scenario", Kind: RecordKind("../../escape-kind")}
		if _, err := s.UpdateDraft(draft.ID, published); err == nil {
			t.Fatal("UpdateDraft accepted an invalid kind path component")
		}
		got, err := s.Get(draft.ID)
		if err != nil || !got.Draft {
			t.Fatalf("draft after rejected publication = %+v, err=%v", got, err)
		}
	})

	t.Run("failed draft publication keeps private draft", func(t *testing.T) {
		draft := Record{ID: "draft-escape", Draft: true}
		if err := s.Create(draft); err != nil {
			t.Fatalf("Create draft: %v", err)
		}
		published := Record{ID: draft.ID, Scenario: "../../escape-draft", Kind: KindFix}
		if _, err := s.UpdateDraft(draft.ID, published); err == nil {
			t.Fatal("UpdateDraft accepted a scenario path that escapes the records root")
		}
		got, err := s.Get(draft.ID)
		if err != nil {
			t.Fatalf("draft after rejected publication: %v", err)
		}
		if !got.Draft {
			t.Fatal("rejected publication removed or exposed the private draft")
		}
		outside := filepath.Join(base, "escape-draft", string(KindFix), draft.ID+".json")
		if _, err := os.Stat(outside); !os.IsNotExist(err) {
			t.Fatalf("outside published path stat error = %v, want not-exist", err)
		}
	})
}
