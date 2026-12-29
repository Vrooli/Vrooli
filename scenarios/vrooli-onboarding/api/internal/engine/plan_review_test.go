package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

func TestPlanReviewKeepsPrivateSourceOutOfHandleAndJournal(t *testing.T) {
	source := "https://packages.example/private?token=secret"
	id, err := newOpaqueID("plan")
	if err != nil {
		t.Fatal(err)
	}
	wish := &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "calc", Source: source}}}
	if err := persistPlanReview(context.Background(), id, []*libraryv1.Wish{wish}, installation.Now().Add(libraryPlanTTL)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(id, "secret") || strings.Contains(id, "packages") {
		t.Fatalf("handle exposed the source: %s", id)
	}
	if page, ok := (Changes{}).PageOf(id); !ok || page != "/plan?review="+id {
		t.Fatalf("page = %q, %v", page, ok)
	}
	agreedWish, err := appinstall.Wish{Action: appinstall.ActionAdd, App: "calc", Source: source}.MarshalPrivate()
	if err != nil {
		t.Fatal(err)
	}
	valueBytes, err := json.Marshal(struct {
		Wish   json.RawMessage `json:"wish"`
		Digest string          `json:"digest"`
	}{Wish: agreedWish, Digest: "digest"})
	if err != nil {
		t.Fatal(err)
	}
	value := string(valueBytes)
	plan := library.Plan{
		Digest: "digest",
		Steps: []library.Step{{
			Change: &libraryv1.Change{Id: "add_package:calc", Kind: libraryv1.ChangeKind_CHANGE_KIND_ADD_APP, SubjectId: "calc", SubjectName: "Calc", Sentence: "Calc is added."},
			Action: applydomain.AddPackage, Subject: "calc", Value: value,
		}},
	}
	if err := sealPlanSources(&plan, id); err != nil {
		t.Fatal(err)
	}
	sealed, err := applydomain.ReadAgreedPackage(plan.Steps[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	if sealed.Wish.Source != "" || sealed.SourceReview != id {
		t.Fatalf("sealed source = %q, review = %q", sealed.Wish.Source, sealed.SourceReview)
	}
	run, err := libraryRun(plan)
	if err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(record), source) || strings.Contains(string(record), "secret") {
		t.Fatalf("journal exposed source: %s", record)
	}
	if !strings.Contains(string(record), id) {
		t.Fatalf("journal lost the review handle: %s", record)
	}
	got, err := resolvePlanReviewSource(id, "calc", appinstall.ActionAdd)
	if err != nil || got != source {
		t.Fatalf("resolved source = %q, %v", got, err)
	}

	now := installation.Now
	t.Cleanup(func() { installation.Now = now })
	installation.Now = func() time.Time { return now().Add(libraryPlanTTL + time.Second) }
	if _, ok := (Changes{}).PageOf(id); ok {
		t.Fatal("expired review still has a page")
	}
	if _, err := resolvePlanReviewSource(id, "calc", appinstall.ActionAdd); err == nil {
		t.Fatal("expired review still resolved the source")
	}
	path, err := planReviewPath(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expired review record remains, err=%v", err)
	}
}

func TestPlanReviewLiftsUpdateStoredWishesWithoutExposingSource(t *testing.T) {
	source := "https://packages.example/private?token=secret"
	id, err := newOpaqueID("plan")
	if err != nil {
		t.Fatal(err)
	}
	wishes := []*libraryv1.Wish{
		{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "calc", Source: source}}},
		{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "tides", Source: source}}},
	}
	if err := persistPlanReview(context.Background(), id, wishes, installation.Now().Add(libraryPlanTTL)); err != nil {
		t.Fatal(err)
	}
	lifts := []*libraryv1.Lift{
		{AppId: "calc", Kind: libraryv1.LiftKind_LIFT_KIND_WITHOUT_COPY},
		{AppId: "tides", Kind: libraryv1.LiftKind_LIFT_KIND_SET_MINE_ASIDE},
	}
	if err := applyReviewLifts(wishes, lifts); err != nil {
		t.Fatal(err)
	}
	if !wishes[0].GetAddApp().GetWithoutCopy() || !wishes[1].GetUpdateApp().GetSetMineAside() {
		t.Fatalf("wishes = %+v", wishes)
	}
	if wishes[0].GetAddApp().GetSource() != source || wishes[1].GetUpdateApp().GetSource() != source {
		t.Fatalf("lift changed source: %+v", wishes)
	}
	if err := persistPlanReview(context.Background(), id, wishes, installation.Now().Add(libraryPlanTTL)); err != nil {
		t.Fatal(err)
	}
	record, err := loadPlanReview(id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(record.Wishes[0]), "withoutCopy") || !strings.Contains(string(record.Wishes[0]), source) {
		t.Fatalf("stored review = %s", record.Wishes[0])
	}
	if got, err := resolvePlanReviewSource(id, "calc", appinstall.ActionAdd); err != nil || got != source {
		t.Fatalf("resolved source = %q, %v", got, err)
	}
	bad := []*libraryv1.Lift{{AppId: "missing", Kind: libraryv1.LiftKind_LIFT_KIND_TRY_AGAIN}}
	if err := applyReviewLifts(wishes, bad); err == nil {
		t.Fatal("unknown lift app was accepted")
	}
	wrong := []*libraryv1.Lift{{AppId: "calc", Kind: libraryv1.LiftKind_LIFT_KIND_SET_MINE_ASIDE}}
	if err := applyReviewLifts(wishes, wrong); err == nil {
		t.Fatal("inapplicable lift was accepted")
	}
}

func TestPlanReviewExpiryClearsPrivateSource(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	record := planReviewRecord{
		Target: localTarget, PlanID: "plan-expired",
		ExpiresAt: now.Add(-time.Second).Format(time.RFC3339),
	}
	path, err := planReviewPath(record.PlanID)
	if err != nil {
		t.Fatal(err)
	}
	writeRetentionFixture(t, path, record)
	if err := planReviewExpiry(record, now); err != errPlanMoved {
		t.Fatalf("expiry = %v, want moved", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expired plan review still exists, err=%v", err)
	}
}

func TestCleanupPlanReviewsRemovesOnlyExpired(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	writeRetentionFixture(t, filepath.Join(dir, "expired.json"), planReviewRecord{ExpiresAt: now.Add(-time.Minute).Format(time.RFC3339)})
	writeRetentionFixture(t, filepath.Join(dir, "active.json"), planReviewRecord{ExpiresAt: now.Add(time.Minute).Format(time.RFC3339)})
	if err := os.WriteFile(filepath.Join(dir, "corrupt.json"), []byte("not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cleanupPlanReviews(dir, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "expired.json")); !os.IsNotExist(err) {
		t.Fatalf("expired review remains, err=%v", err)
	}
	for _, name := range []string{"active.json", "corrupt.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("protected review %s missing: %v", name, err)
		}
	}
}
