// Package workbackup saves a person's app data through Data Backup Manager's
// existing targets, plans and runs. It owns no archive format: it chooses the
// app-data target from the repository contract, previews one manual plan and
// reports Data Backup Manager's own partial outcomes.
package workbackup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

const (
	Owner       = "vrooli"
	Name        = "apps"
	Kind        = "filesystem"
	TargetLabel = "Your app data"
	PlanName    = "Cepheus backup of your work"

	// MaxReceipts bounds the small idempotency record this package owns.
	MaxReceipts = 50
)

var (
	ErrUnavailable = errors.New("the app that keeps copies does not answer")
	ErrBlocked     = errors.New("there is nothing to save right now")
	// ErrPreviewChanged means the destination, target or plan changed after the
	// preview. Nothing was started; the person reviews again.
	ErrPreviewChanged = errors.New("the backup changed since it was previewed. Review it again")
	// ErrRunNotFound means the caller named a run this app did not start, or
	// one Data Backup Manager no longer knows. It never exposes another run.
	ErrRunNotFound = errors.New("that backup run is not known here")
	ErrNotSaved    = errors.New("save your app data first, then check the saved copy")
	ErrUnsupported = errors.New("this backup app cannot check saved copies")
	ErrCheckActive = errors.New("a check is already running")
	// ErrStale means Data Backup Manager answered about a different item than
	// the one this flow asked about. Its answer is not accepted as evidence.
	ErrStale = errors.New("the backup app returned a check for something else")
)

type Destination struct {
	ID, Name string
}

type Target struct {
	ID, Owner, Name, Kind, Locator string
}

type Plan struct {
	ID             string
	Name           string
	TargetIDs      []string
	DestinationIDs []string
	Schedule       string
	Enabled        bool
}

type Incident struct {
	Code, Message, NextAction string
}

type Outcome struct {
	TargetID, DestinationID string
	Status                  string
	Bytes                   int64
	Error                   string
	Warning                 string
}

type Run struct {
	ID, PlanID, Status, Error, NextAction string
	Finished, Succeeded                   bool
	Outcomes                              []Outcome
}

// TargetStatus is the backup app's freshness rollup for the app-data item.
type TargetStatus struct {
	TargetID      string
	LastSuccessAt time.Time
}

// Verification is one successful scratch-only verify restore recorded by Data
// Backup Manager. Checksum is the owner's evidence that restored content matched.
type Verification struct {
	ID, TargetID, DestinationID, SnapshotID, Checksum string
	At                                                time.Time
}

// Drill is one practice restore owned by Data Backup Manager. Status is one of
// requested, running, verified, failed, not_tested or unknown.
type Drill struct {
	ID, PlanID, TargetID, DestinationID, SnapshotID string
	Status, Error, NextAction                       string
	RequestedAt, FinishedAt                         time.Time
}

type DrillPreview struct {
	Eligible                        bool
	PlanID, TargetID, DestinationID string
	SnapshotID, Reason              string
	Warnings                        []string
}

// Check is what can safely be said about the saved app-data copy. Proof only
// comes from Data Backup Manager's own verify restores; a save alone is never
// treated as proven.
type Check struct {
	Available          bool
	Saved              bool
	DestinationID      string
	DestinationName    string
	SavedAt            time.Time
	VerifiedAt         time.Time
	VerifiedSnapshotID string
	LatestSnapshotID   string
	Current            bool
	Status             string
	Message            string
	NextAction         string
	CheckID            string
	CanCheck           bool
	Reason             string
}

// Backend is the narrow part of Data Backup Manager this flow uses. Every
// method calls the backup owner; none writes a snapshot itself or restores over
// live data.
type Backend interface {
	Destinations(ctx context.Context) ([]Destination, error)
	Targets(ctx context.Context, owner string) ([]Target, error)
	RegisterTarget(ctx context.Context, target Target) (Target, error)
	Plans(ctx context.Context) ([]Plan, error)
	CreatePlan(ctx context.Context, name string, targetIDs, destinationIDs []string) (Plan, error)
	Preflight(ctx context.Context, planID string) (bool, []Incident, error)
	TriggerRun(ctx context.Context, planID string) (Run, error)
	GetRun(ctx context.Context, runID string) (Run, error)
	TargetStatus(ctx context.Context, targetID string) (TargetStatus, bool, error)
	Verifications(ctx context.Context, targetID string) ([]Verification, error)
	Drills(ctx context.Context, planID, targetID string) ([]Drill, error)
	PreviewDrill(ctx context.Context, planID, targetID, destinationID string) (DrillPreview, error)
	RunDrill(ctx context.Context, planID, targetID, destinationID, key string) (Drill, error)
}

type Service struct {
	Backend  Backend
	AppsRoot string
	StateDir string
	// ManagePage returns the address of the backup app's plans page, empty when unavailable.
	ManagePage func(ctx context.Context, path string) string
	Computer   func() *libraryv1.Computer

	mu sync.Mutex
	// owned keeps recent run ids this Service started even when StateDir is
	// unavailable; durable receipts cover the next process.
	owned map[string]struct{}
}

type Preview struct {
	Digest        string
	DestinationID string
	Destination   string
	Sentence      string
	Blocked       bool
	Reason        string
	PlanID        string
	CreatesPlan   bool
	Warnings      []string
	// private to a start after rechecking the same preview
	targetID string
}

type receiptRun struct {
	RunID         string `json:"run_id"`
	DestinationID string `json:"destination_id"`
	Digest        string `json:"digest"`
}

type receiptCheck struct {
	CheckID       string `json:"check_id"`
	DestinationID string `json:"destination_id"`
	Digest        string `json:"digest"`
}

type receipt struct {
	Runs   map[string]receiptRun   `json:"runs,omitempty"`
	Checks map[string]receiptCheck `json:"checks,omitempty"`
}

func digestOf(destination Destination, target Target, planID string, createsPlan bool) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		Owner, Name, Kind, target.Locator, destination.ID, destination.Name, planID, fmt.Sprint(createsPlan),
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (s *Service) appsRoot() (string, error) {
	root := strings.TrimSpace(s.AppsRoot)
	if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return "", errors.New("the app data folder is not known on this computer")
	}
	return root, nil
}

func (s *Service) hasWork() (bool, error) {
	root, err := s.appsRoot()
	if err != nil {
		return false, err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			return true, nil
		}
	}
	return false, nil
}

type Read struct {
	Available    bool
	HasWork      bool
	Trouble      string
	Destinations []Destination
	ManageHref   string
	RestoreHref  string
	LastCopyAt   time.Time
}

func (s *Service) Get(ctx context.Context) Read {
	out := Read{ManageHref: page(s, ctx, "/plans"), RestoreHref: page(s, ctx, "/restores")}
	if s.Backend == nil {
		out.Trouble = "The app that keeps copies is not on this computer."
		return out
	}
	destinations, err := s.Backend.Destinations(ctx)
	if err != nil {
		out.Trouble = "The app that keeps copies does not answer, so we cannot say whether your work can be saved."
		return out
	}
	work, err := s.hasWork()
	if err != nil {
		out.Trouble = "Your app data could not be checked."
		return out
	}
	out.Available, out.HasWork, out.Destinations = true, work, destinations
	if root, rootErr := s.appsRoot(); rootErr == nil {
		if target, findErr := s.findTarget(ctx, root); findErr == nil && target != nil {
			if status, found, statusErr := s.Backend.TargetStatus(ctx, target.ID); statusErr == nil && found {
				out.LastCopyAt = status.LastSuccessAt
			}
		}
	}
	if len(destinations) == 0 {
		out.Trouble = "No place for a copy is set up yet. Add one in Data Backup Manager first."
	}
	return out
}

func (s *Service) findTarget(ctx context.Context, root string) (*Target, error) {
	targets, err := s.Backend.Targets(ctx, Owner)
	if err != nil {
		return nil, err
	}
	for _, target := range targets {
		if target.Name != Name {
			continue
		}
		if target.Kind != "" && target.Kind != Kind || target.Locator != root {
			return nil, fmt.Errorf("%w: an app data backup item already points somewhere else", ErrBlocked)
		}
		return &target, nil
	}
	return nil, nil
}

func (s *Service) findPlan(ctx context.Context, targetID, destinationID string) (*Plan, error) {
	plans, err := s.Backend.Plans(ctx)
	if err != nil {
		return nil, err
	}
	for _, plan := range plans {
		if targetID == "" || len(plan.TargetIDs) != 1 || plan.TargetIDs[0] != targetID ||
			len(plan.DestinationIDs) != 1 || plan.DestinationIDs[0] != destinationID || plan.Schedule != "" {
			continue
		}
		return &plan, nil
	}
	return nil, nil
}

func page(s *Service, ctx context.Context, path string) string {
	if s.ManagePage == nil {
		return ""
	}
	return s.ManagePage(ctx, path)
}

// Plan reads the backup owner and returns one exact manual backup preview. It
// creates no target, plan or run.
func (s *Service) Plan(ctx context.Context, destinationID string) (Preview, error) {
	if s.Backend == nil {
		return Preview{Blocked: true, Reason: "The app that keeps copies is not on this computer."}, nil
	}
	root, err := s.appsRoot()
	if err != nil {
		return Preview{Blocked: true, Reason: err.Error()}, nil
	}
	has, err := s.hasWork()
	if err != nil {
		return Preview{Blocked: true, Reason: "Your app data could not be checked."}, nil
	}
	if !has {
		return Preview{Blocked: true, Reason: "There is no app data to save yet."}, nil
	}
	destinations, err := s.Backend.Destinations(ctx)
	if err != nil {
		return Preview{}, ErrUnavailable
	}
	if len(destinations) == 0 {
		return Preview{Blocked: true, Reason: "No place for a copy is set up yet. Add one in Data Backup Manager first."}, nil
	}
	destination := destinations[0]
	if destinationID != "" {
		found := false
		for _, one := range destinations {
			if one.ID == destinationID {
				destination, found = one, true
				break
			}
		}
		if !found {
			return Preview{Blocked: true, Reason: "That backup place is not on this computer."}, nil
		}
	}
	target, err := s.findTarget(ctx, root)
	if err != nil {
		if errors.Is(err, ErrBlocked) {
			return Preview{Blocked: true, Reason: err.Error()}, nil
		}
		return Preview{}, ErrUnavailable
	}
	targetID := ""
	if target != nil {
		targetID = target.ID
	}
	var plan *Plan
	if targetID != "" {
		if plan, err = s.findPlan(ctx, targetID, destination.ID); err != nil {
			return Preview{}, ErrUnavailable
		}
	}
	preview := Preview{
		DestinationID: destination.ID, Destination: destination.Name, targetID: targetID,
		Sentence: "Save your app data to " + destination.Name + ".",
	}
	if plan != nil {
		preview.PlanID, preview.Sentence = plan.ID, "Save your app data to "+destination.Name+" with the manual backup already set up for it."
	} else {
		preview.CreatesPlan = true
		preview.Sentence += " A manual-only backup for your app data is created for this place."
	}
	if plan != nil {
		ready, incidents, err := s.Backend.Preflight(ctx, plan.ID)
		if err != nil {
			return Preview{}, ErrUnavailable
		}
		if !ready {
			preview.Blocked = true
			for _, incident := range incidents {
				text := strings.TrimSpace(incident.Message)
				if text == "" {
					text = incident.Code
				}
				if incident.NextAction != "" {
					text += " " + incident.NextAction
				}
				if text != "" {
					preview.Warnings = append(preview.Warnings, text)
				}
			}
			if len(preview.Warnings) == 0 {
				preview.Reason = "The backup place is not ready right now."
			} else {
				preview.Reason = strings.Join(preview.Warnings, " ")
			}
		}
	}
	t := Target{ID: targetID, Owner: Owner, Name: Name, Kind: Kind, Locator: root}
	preview.Digest = digestOf(destination, t, preview.PlanID, preview.CreatesPlan)
	return preview, nil
}

func (s *Service) receiptPath() (string, error) {
	dir := strings.TrimSpace(s.StateDir)
	if dir == "" {
		return "", nil
	}
	return filepath.Join(dir, "work-backup.json"), nil
}

func (s *Service) readReceipts() receipt {
	r := receipt{Runs: map[string]receiptRun{}, Checks: map[string]receiptCheck{}}
	path, err := s.receiptPath()
	if err != nil || path == "" {
		return r
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return r
	}
	_ = json.Unmarshal(raw, &r)
	if r.Runs == nil {
		r.Runs = map[string]receiptRun{}
	}
	if r.Checks == nil {
		r.Checks = map[string]receiptCheck{}
	}
	return r
}

func (s *Service) writeReceipts(r receipt) error {
	path, err := s.receiptPath()
	if err != nil || path == "" {
		return nil
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if len(r.Runs) > MaxReceipts {
		// Keep the newest map entries is not ordered; dropping any is safe: the
		// key only prevents a duplicate run for a completed request.
		for key := range r.Runs {
			delete(r.Runs, key)
			if len(r.Runs) <= MaxReceipts {
				break
			}
		}
	}
	if len(r.Checks) > MaxReceipts {
		for key := range r.Checks {
			delete(r.Checks, key)
			if len(r.Checks) <= MaxReceipts {
				break
			}
		}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(path, raw, 0o600)
}

// Start creates the app data target and a manual-only plan when needed, then
// asks Data Backup Manager to run that plan. The same idempotency key returns
// the same run id.
func (s *Service) Start(ctx context.Context, destinationID, planDigest, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Backend == nil {
		return "", false, ErrUnavailable
	}
	if strings.TrimSpace(key) == "" || len(key) > 128 {
		return "", false, errors.New("a backup request needs a name to recognise a retry")
	}
	receipts := s.readReceipts()
	if prior, ok := receipts.Runs[key]; ok && prior.RunID != "" {
		if prior.DestinationID != destinationID || prior.Digest != planDigest {
			return "", false, ErrPreviewChanged
		}
		return prior.RunID, true, nil
	}
	preview, err := s.Plan(ctx, destinationID)
	if err != nil {
		return "", false, err
	}
	if preview.Blocked {
		if preview.Reason == "" {
			preview.Reason = "there is nothing to save right now"
		}
		return "", false, fmt.Errorf("%w: %s", ErrBlocked, preview.Reason)
	}
	if preview.Digest != planDigest {
		return "", false, ErrPreviewChanged
	}
	root, err := s.appsRoot()
	if err != nil {
		return "", false, err
	}
	targetID := preview.targetID
	if targetID == "" {
		created, err := s.Backend.RegisterTarget(ctx, Target{Owner: Owner, Name: Name, Kind: Kind, Locator: root})
		if err != nil {
			return "", false, err
		}
		if created.ID == "" {
			return "", false, errors.New("the backup app did not give the app data item an id")
		}
		targetID = created.ID
	}
	planID := preview.PlanID
	if planID == "" {
		existing, err := s.findPlan(ctx, targetID, preview.DestinationID)
		if err != nil {
			return "", false, ErrUnavailable
		}
		if existing != nil {
			planID = existing.ID
		} else {
			plan, err := s.Backend.CreatePlan(ctx, PlanName, []string{targetID}, []string{preview.DestinationID})
			if err != nil {
				return "", false, err
			}
			planID = plan.ID
		}
	}
	ready, incidents, err := s.Backend.Preflight(ctx, planID)
	if err != nil {
		return "", false, ErrUnavailable
	}
	if !ready {
		text := "The backup cannot run right now."
		for _, incident := range incidents {
			if strings.TrimSpace(incident.Message) != "" {
				text += " " + strings.TrimSpace(incident.Message)
			}
		}
		return "", false, fmt.Errorf("%w: %s", ErrBlocked, text)
	}
	run, err := s.Backend.TriggerRun(ctx, planID)
	if err != nil {
		return "", false, err
	}
	if run.ID == "" {
		return "", false, errors.New("the backup app started a run without an id")
	}
	receipts.Runs[key] = receiptRun{RunID: run.ID, DestinationID: destinationID, Digest: planDigest}
	s.rememberRunLocked(run.ID)
	if err := s.writeReceipts(receipts); err != nil {
		return run.ID, false, fmt.Errorf("the backup started, but its retry receipt was not saved: %w", err)
	}
	return run.ID, false, nil
}

func (s *Service) rememberRunLocked(runID string) {
	if s.owned == nil {
		s.owned = map[string]struct{}{}
	}
	s.owned[runID] = struct{}{}
}

func (s *Service) ownsRun(runID string) bool {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.owned[runID]; ok {
		return true
	}
	for _, one := range s.readReceipts().Runs {
		if one.RunID == runID {
			return true
		}
	}
	return false
}

// Run reads Data Backup Manager's run and reports partial outcomes as they are.
// Only runs this app started are readable; unowned or unknown ids are refused
// before asking Data Backup Manager. Upstream details stay in its own logs.
func (s *Service) Run(ctx context.Context, runID string) (Run, error) {
	if s.Backend == nil {
		return Run{}, ErrUnavailable
	}
	if !s.ownsRun(runID) {
		return Run{}, ErrRunNotFound
	}
	run, err := s.Backend.GetRun(ctx, strings.TrimSpace(runID))
	if err != nil {
		switch {
		case errors.Is(err, ErrRunNotFound):
			return Run{}, ErrRunNotFound
		case errors.Is(err, ErrUnavailable):
			return Run{}, ErrUnavailable
		default:
			return Run{}, ErrUnavailable
		}
	}
	if strings.TrimSpace(run.ID) == "" || strings.TrimSpace(run.ID) != strings.TrimSpace(runID) {
		return Run{}, ErrUnavailable
	}
	return run, nil
}

func destinationOf(destinations []Destination, id string) (Destination, bool) {
	if len(destinations) == 0 {
		return Destination{}, false
	}
	if id == "" {
		return destinations[0], true
	}
	for _, one := range destinations {
		if one.ID == id {
			return one, true
		}
	}
	return Destination{}, false
}

func isActiveDrill(status string) bool { return status == "requested" || status == "running" }

func newerDrill(a, b Drill) bool {
	if !a.RequestedAt.Equal(b.RequestedAt) {
		return a.RequestedAt.After(b.RequestedAt)
	}
	return a.FinishedAt.After(b.FinishedAt)
}

func checkBackendErr(err error) error {
	switch {
	case errors.Is(err, ErrUnsupported), errors.Is(err, ErrUnavailable), errors.Is(err, ErrCheckActive),
		errors.Is(err, ErrBlocked), errors.Is(err, ErrPreviewChanged), errors.Is(err, ErrStale), errors.Is(err, ErrNotSaved):
		return err
	default:
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
}

// Check reports freshness and what Data Backup Manager actually verified for
// one app-data destination. A successful save alone is never reported as
// proven, and a later failed or interrupted check never clears an earlier proof.
func (s *Service) Check(ctx context.Context, destinationID string) Check {
	unavailable := func(message string) Check {
		return Check{Status: "unavailable", Message: message}
	}
	if s.Backend == nil {
		return unavailable("The app that keeps copies is not on this computer.")
	}
	root, err := s.appsRoot()
	if err != nil {
		return unavailable(err.Error())
	}
	destinations, err := s.Backend.Destinations(ctx)
	if err != nil {
		return unavailable("The app that keeps copies does not answer, so we cannot check the saved copy.")
	}
	destination, found := destinationOf(destinations, destinationID)
	if !found {
		message := "That backup place is not on this computer."
		return Check{Available: true, Status: "no_copy", Message: message, Reason: message}
	}
	out := Check{Available: true, DestinationID: destination.ID, DestinationName: destination.Name}
	unsupported := func() Check {
		out.Available, out.Status, out.Message = false, "unsupported", ErrUnsupported.Error()
		return out
	}
	failed := func(err error) Check {
		if errors.Is(err, ErrUnsupported) {
			return unsupported()
		}
		out.Available, out.Status = false, "unavailable"
		out.Message = "The app that keeps copies does not answer, so we cannot check the saved copy."
		return out
	}
	target, err := s.findTarget(ctx, root)
	if err != nil {
		if errors.Is(err, ErrBlocked) {
			out.Status, out.Reason, out.Message = "stale", err.Error(), err.Error()
			return out
		}
		return failed(err)
	}
	if target == nil {
		out.Status, out.Reason = "no_copy", "Save your app data first, then check the saved copy."
		return out
	}
	status, hasStatus, err := s.Backend.TargetStatus(ctx, target.ID)
	if err != nil {
		return failed(err)
	}
	plan, err := s.findPlan(ctx, target.ID, destination.ID)
	if err != nil {
		return failed(err)
	}
	if plan == nil {
		out.Status, out.Reason = "no_copy", "Save your app data first, then check the saved copy."
		return out
	}
	preview, err := s.Backend.PreviewDrill(ctx, plan.ID, target.ID, destination.ID)
	if err != nil {
		return failed(err)
	}
	if preview.PlanID != plan.ID || preview.TargetID != target.ID || preview.DestinationID != destination.ID {
		out.Status, out.Reason, out.Message = "stale", ErrStale.Error(), ErrStale.Error()
		return out
	}
	out.LatestSnapshotID = preview.SnapshotID
	out.Saved = preview.Eligible || preview.SnapshotID != ""
	if out.Saved && hasStatus {
		out.SavedAt = status.LastSuccessAt
	}
	drills, err := s.Backend.Drills(ctx, plan.ID, target.ID)
	if err != nil {
		return failed(err)
	}
	var active, latest *Drill
	for i := range drills {
		one := drills[i]
		if one.PlanID != "" && one.PlanID != plan.ID || one.TargetID != "" && one.TargetID != target.ID || one.DestinationID != destination.ID {
			continue
		}
		copy := one
		if isActiveDrill(one.Status) && (active == nil || newerDrill(copy, *active)) {
			active = &copy
		}
		if latest == nil || newerDrill(copy, *latest) {
			latest = &copy
		}
	}
	verifications, err := s.Backend.Verifications(ctx, target.ID)
	if err != nil {
		return failed(err)
	}
	var proof *Verification
	for i := range verifications {
		one := verifications[i]
		if one.TargetID != "" && one.TargetID != target.ID || one.DestinationID != destination.ID || one.At.IsZero() {
			continue
		}
		if proof == nil || one.At.After(proof.At) {
			copy := one
			proof = &copy
		}
	}
	if proof != nil {
		out.VerifiedAt, out.VerifiedSnapshotID = proof.At, proof.SnapshotID
	}
	out.CanCheck = preview.Eligible && preview.SnapshotID != ""
	if !out.CanCheck {
		out.Reason = preview.Reason
		if out.Reason == "" {
			out.Reason = "The backup app cannot check this saved copy right now."
		}
	}
	switch {
	case active != nil:
		out.Status, out.CheckID, out.CanCheck, out.Reason = "checking", active.ID, false, "A check is already running."
	case latest != nil:
		out.CheckID = latest.ID
		switch latest.Status {
		case "verified":
			out.Status = "verified"
			if !latest.FinishedAt.IsZero() && latest.FinishedAt.After(out.VerifiedAt) {
				out.VerifiedAt, out.VerifiedSnapshotID = latest.FinishedAt, latest.SnapshotID
			}
			if out.VerifiedAt.IsZero() {
				out.VerifiedAt, out.VerifiedSnapshotID = latest.FinishedAt, latest.SnapshotID
			} else if out.VerifiedSnapshotID == "" {
				out.VerifiedSnapshotID = latest.SnapshotID
			}
			out.Current = out.VerifiedSnapshotID != "" && out.VerifiedSnapshotID == out.LatestSnapshotID
		case "failed":
			out.Status, out.Message, out.NextAction, out.Current = "failed", latest.Error, latest.NextAction, false
		case "not_tested":
			out.Status, out.Message, out.NextAction, out.Current = "interrupted", latest.Error, latest.NextAction, false
		default:
			out.Status, out.Current, out.CanCheck = "unknown", false, false
			out.Message = "The backup app reported a check state this version does not understand."
			if out.Reason == "" {
				out.Reason = out.Message
			}
		}
	case !out.Saved:
		out.Status, out.CanCheck = "no_copy", false
		if preview.Reason != "" {
			out.Reason = preview.Reason
		} else {
			out.Reason = "Save your app data first, then check the saved copy."
		}
	case !out.VerifiedAt.IsZero():
		out.Status = "verified"
		out.Current = out.VerifiedSnapshotID != "" && out.VerifiedSnapshotID == out.LatestSnapshotID
	default:
		out.Status = "never"
	}
	return out
}

// StartCheck asks Data Backup Manager's existing practice restore to verify the
// latest saved copy in scratch. It never creates a target or plan for a check,
// never restores over live data, and the same key returns the same check.
func (s *Service) StartCheck(ctx context.Context, destinationID, planDigest, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Backend == nil {
		return "", false, ErrUnavailable
	}
	if strings.TrimSpace(key) == "" || len(key) > 128 {
		return "", false, errors.New("a check needs a name to recognise a retry")
	}
	receipts := s.readReceipts()
	if prior, ok := receipts.Checks[key]; ok && prior.CheckID != "" {
		if prior.DestinationID != destinationID || prior.Digest != planDigest {
			return "", false, ErrPreviewChanged
		}
		return prior.CheckID, true, nil
	}
	preview, err := s.Plan(ctx, destinationID)
	if err != nil {
		return "", false, err
	}
	if preview.Blocked {
		reason := preview.Reason
		if reason == "" {
			reason = "there is nothing to check right now"
		}
		return "", false, fmt.Errorf("%w: %s", ErrBlocked, reason)
	}
	if preview.Digest != planDigest {
		return "", false, ErrPreviewChanged
	}
	if preview.PlanID == "" || preview.CreatesPlan || preview.targetID == "" {
		return "", false, ErrNotSaved
	}
	destinationID = preview.DestinationID
	targetID := preview.targetID
	remember := func(checkID string, reused bool) (string, bool, error) {
		receipts.Checks[key] = receiptCheck{CheckID: checkID, DestinationID: destinationID, Digest: planDigest}
		if err := s.writeReceipts(receipts); err != nil {
			return checkID, reused, fmt.Errorf("the check is known, but its retry receipt was not saved: %w", err)
		}
		return checkID, reused, nil
	}
	drills, err := s.Backend.Drills(ctx, preview.PlanID, targetID)
	if err != nil {
		return "", false, checkBackendErr(err)
	}
	for _, one := range drills {
		if one.PlanID != "" && one.PlanID != preview.PlanID || one.TargetID != "" && one.TargetID != targetID || one.DestinationID != destinationID {
			continue
		}
		if isActiveDrill(one.Status) && one.ID != "" {
			return remember(one.ID, true)
		}
	}
	drillPreview, err := s.Backend.PreviewDrill(ctx, preview.PlanID, targetID, destinationID)
	if err != nil {
		return "", false, checkBackendErr(err)
	}
	if drillPreview.PlanID != preview.PlanID || drillPreview.TargetID != targetID || drillPreview.DestinationID != destinationID {
		return "", false, ErrStale
	}
	if !drillPreview.Eligible {
		if drillPreview.SnapshotID == "" {
			return "", false, ErrNotSaved
		}
		reason := drillPreview.Reason
		if reason == "" {
			reason = "the saved copy cannot be checked right now"
		}
		return "", false, fmt.Errorf("%w: %s", ErrBlocked, reason)
	}
	drill, err := s.Backend.RunDrill(ctx, preview.PlanID, targetID, destinationID, key)
	if err != nil {
		if errors.Is(err, ErrCheckActive) {
			if current, listErr := s.Backend.Drills(ctx, preview.PlanID, targetID); listErr == nil {
				for _, one := range current {
					if one.DestinationID == destinationID && isActiveDrill(one.Status) && one.ID != "" {
						return remember(one.ID, true)
					}
				}
			}
		}
		return "", false, checkBackendErr(err)
	}
	if drill.ID == "" {
		return "", false, errors.New("the backup app started a check without an id")
	}
	if drill.PlanID != preview.PlanID || drill.TargetID != targetID || drill.DestinationID != destinationID {
		return "", false, ErrStale
	}
	return remember(drill.ID, false)
}

// TargetID returns the app-data target id when it is already registered.
func (s *Service) TargetID(ctx context.Context) string {
	if s.Backend == nil {
		return ""
	}
	root, err := s.appsRoot()
	if err != nil {
		return ""
	}
	target, err := s.findTarget(ctx, root)
	if err != nil || target == nil {
		return ""
	}
	return target.ID
}
