package appreports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
)

type memoryRepo struct {
	record Record
	cap    string
}

func (r *memoryRepo) Reserve(_ context.Context, in Submission) (Record, error) {
	if r.record.ID == "" {
		r.cap = in.ScreenshotCap
		r.record = Record{ID: in.ID, Owner: in.Owner, PayloadHash: in.PayloadHash, Scenario: in.Scenario, OwnerURL: in.OwnerURL, Variant: in.Variant, Severity: in.Severity, Title: in.Title, Description: in.Description, Logs: in.Logs, Inspect: in.Inspect, ScreenshotPNG: in.ScreenshotPNG, ScreenshotURL: in.ScreenshotURL, NotificationBody: in.NotificationBody, Status: "pending", UpdatedAt: in.Now}
	}
	if r.record.Owner != in.Owner {
		return Record{}, ErrNotFound
	}
	if r.record.PayloadHash != in.PayloadHash {
		return Record{}, ErrConflict
	}
	return r.record, nil
}
func (r *memoryRepo) Get(_ context.Context, owner, id string) (Record, error) {
	if r.record.ID != id || r.record.Owner != owner {
		return Record{}, ErrNotFound
	}
	return r.record, nil
}
func (r *memoryRepo) Reconcile(_ context.Context, owner, id string, now time.Time) (Record, error) {
	if r.record.ID != id || r.record.Owner != owner {
		return Record{ID: id, Owner: owner, Status: "not_found", UpdatedAt: now}, nil
	}
	return r.record, nil
}
func (r *memoryRepo) SetResult(_ context.Context, owner, id, status, notificationID string, now time.Time) error {
	if r.record.ID != id || r.record.Owner != owner {
		return ErrNotFound
	}
	r.record.Status = status
	r.record.NotificationID = notificationID
	r.record.UpdatedAt = now
	return nil
}
func (r *memoryRepo) Screenshot(_ context.Context, id, cap string) ([]byte, error) {
	left := sha256.Sum256([]byte(r.cap))
	right := sha256.Sum256([]byte(cap))
	if r.record.ID != id || hex.EncodeToString(left[:]) != hex.EncodeToString(right[:]) {
		return nil, ErrNotFound
	}
	return r.record.ScreenshotPNG, nil
}

type fakeSender struct {
	calls int
	fail  bool
	key   string
}

func (s *fakeSender) Send(_ context.Context, _, _, _, _, key, _ string) (Notification, error) {
	s.calls++
	s.key = key
	if s.fail {
		return Notification{}, errors.New("timeout")
	}
	return Notification{ID: "notification-123"}, nil
}
func reportConfig(repo Repository, sender *fakeSender) Config {
	return Config{Repository: repo, Notifications: sender, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://notes.example/", nil }, BuildScreenshotURL: func(_ context.Context, id, cap string) (string, error) {
		return "https://portal.example/reports/" + id + "?cap=" + cap, nil
	}, Now: func() time.Time { return time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC) }}
}
func validSubmission() Submission {
	return Submission{ID: "123e4567-e89b-12d3-a456-426614174000", Owner: "actor-a", Scenario: "notes", OwnerURL: "https://notes.example/", Variant: "live", Severity: "high", Title: "Save button fails", Description: "The Save button remains disabled after I enter a title.", ScreenshotPNG: []byte("\x89PNG\r\n\x1a\nbytes"), Logs: []LogEntry{{Level: "error", Message: "save failed"}}, Inspect: InspectElement{Selector: "button.save", Tag: "button", Width: 44, Height: 44, FontFamily: "Manrope", Color: "rgb(0, 0, 0)"}}
}
func TestUncertainReportRequiresExplicitReconcileAndReturnsDurableReceipt(t *testing.T) {
	repo := &memoryRepo{}
	sender := &fakeSender{fail: true}
	service := NewService(reportConfig(repo, sender))
	first, err := service.Submit(context.Background(), validSubmission())
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "uncertain" || sender.calls != 1 {
		t.Fatalf("first result %#v calls=%d", first, sender.calls)
	}
	second, err := service.Submit(context.Background(), validSubmission())
	if err != nil || second.Status != "uncertain" || sender.calls != 1 {
		t.Fatalf("duplicate submit retried: %#v err=%v calls=%d", second, err, sender.calls)
	}
	sender.fail = false
	receipt, err := service.Reconcile(context.Background(), "actor-a", first.ID)
	if err != nil || receipt.Status != "submitted" || receipt.NotificationID != "notification-123" || sender.calls != 2 || sender.key != "portal-app-report:"+first.ID {
		t.Fatalf("reconcile receipt %#v err=%v calls=%d key=%s", receipt, err, sender.calls, sender.key)
	}
	again, err := service.Get(context.Background(), "actor-a", first.ID)
	if err != nil || again.NotificationID != receipt.NotificationID {
		t.Fatalf("durable receipt %#v err=%v", again, err)
	}
	if _, err = service.Get(context.Background(), "actor-b", first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign actor report read: %v", err)
	}
}

func TestSQLiteReportReceiptAndScreenshotCapabilitySurviveServiceRecreation(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	sender := &fakeSender{}
	service := NewService(reportConfig(repo, sender))
	receipt, err := service.Submit(ctx, validSubmission())
	if err != nil || receipt.Status != "submitted" {
		t.Fatalf("submit %#v err=%v", receipt, err)
	}
	restarted := NewService(reportConfig(NewSQLiteRepository(db), sender))
	stored, err := restarted.Get(ctx, "actor-a", receipt.ID)
	if err != nil || stored.NotificationID != "notification-123" {
		t.Fatalf("durable receipt %#v err=%v", stored, err)
	}
	if err = NewSQLiteRepository(db).SetResult(ctx, "actor-a", receipt.ID, "uncertain", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	stored, err = restarted.Get(ctx, "actor-a", receipt.ID)
	if err != nil || stored.Status != "submitted" || stored.NotificationID != "notification-123" {
		t.Fatalf("submitted receipt regressed %#v err=%v", stored, err)
	}
	capability := strings.SplitN(strings.SplitN(stored.ScreenshotURL, "?cap=", 2)[1], "&", 2)[0]
	image, err := restarted.Screenshot(ctx, receipt.ID, capability)
	if err != nil || string(image) != string(validSubmission().ScreenshotPNG) {
		t.Fatalf("screenshot %q err=%v", image, err)
	}
	if _, err = restarted.Screenshot(ctx, receipt.ID, "wrong-capability-token-000000000000"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong screenshot capability accepted: %v", err)
	}
}

func TestReconcileAbsentReportTombstonesIDBeforeReturningNotFound(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	sender := &fakeSender{}
	service := NewService(reportConfig(repo, sender))
	submission := validSubmission()

	recovered, err := service.Reconcile(ctx, submission.Owner, submission.ID)
	if err != nil || recovered.Status != "not_found" || recovered.ID != submission.ID {
		t.Fatalf("missing report recovery %#v err=%v", recovered, err)
	}
	restarted := NewService(reportConfig(NewSQLiteRepository(db), sender))
	if _, err := restarted.Submit(ctx, submission); !errors.Is(err, ErrClosed) {
		t.Fatalf("late original submit was not closed: %v", err)
	}
	if sender.calls != 0 {
		t.Fatalf("closed report was delivered %d times", sender.calls)
	}

	// Tombstones are actor-scoped. A different authenticated actor can use its
	// own request ID namespace without inheriting another actor's recovery state.
	submission.Owner = "actor-b"
	other, err := restarted.Submit(ctx, submission)
	if err != nil || other.Status != "submitted" || sender.calls != 1 {
		t.Fatalf("foreign actor unexpectedly inherited tombstone: %#v err=%v calls=%d", other, err, sender.calls)
	}
}

func TestUncertainReportReconcilesAfterRepositoryRecreationWithoutNewHubSend(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	sender := &fakeSender{fail: true}
	firstService := NewService(reportConfig(repo, sender))
	first, err := firstService.Submit(ctx, validSubmission())
	if err != nil || first.Status != "uncertain" || sender.calls != 1 {
		t.Fatalf("initial uncertain result %#v err=%v calls=%d", first, err, sender.calls)
	}

	// A service restart retains the exact report identity and delivery state.
	sender.fail = false
	restarted := NewService(reportConfig(NewSQLiteRepository(db), sender))
	repeatedSubmit, err := restarted.Submit(ctx, validSubmission())
	if err != nil || repeatedSubmit.Status != "uncertain" || sender.calls != 1 {
		t.Fatalf("repeat submit sent again after restart: %#v err=%v calls=%d", repeatedSubmit, err, sender.calls)
	}
	recovered, err := restarted.Reconcile(ctx, first.Owner, first.ID)
	if err != nil || recovered.Status != "submitted" || recovered.NotificationID != "notification-123" || sender.calls != 2 || sender.key != "portal-app-report:"+first.ID {
		t.Fatalf("reconciled after restart %#v err=%v calls=%d key=%s", recovered, err, sender.calls, sender.key)
	}
	again, err := restarted.Reconcile(ctx, first.Owner, first.ID)
	if err != nil || again.Status != "submitted" || sender.calls != 2 {
		t.Fatalf("submitted report was sent again: %#v err=%v calls=%d", again, err, sender.calls)
	}
}
