package operatorstate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/coreset"
	"github.com/vrooli/vrooli/internal/installed"
)

// The one move from the settings before 1.4.0 (core, scenarios.enabled and
// scenarios.auto_restart) to one mode for each app.
//
// Modes have a home of their own, `apps`. Older programs stay around: they own
// `scenarios` and drop from it what they do not know, but they keep a whole
// section they do not know. So an older program can save its settings and no
// mode is lost.

// Beside the operator state, each with the moment it was made in its name.
const (
	// beforeModesFile is the exact document a move replaced.
	beforeModesFile = "operator-state.before-modes"
	// afterModesFile is the exact document an undo replaced.
	afterModesFile = "operator-state.after-modes"

	asideTimeLayout = "20060102T150405Z"
)

var (
	ErrModesMoved    = errors.New("the settings were already moved over")
	ErrModesNotMoved = errors.New("there is no move to undo")
	// ErrOlderSettings: the settings still say in the older way what runs here.
	// Programs that are installed may still read them, so only the move, done
	// by the installed vrooli, may change them.
	ErrOlderSettings = errors.New("these settings are from an older Vrooli, and nothing was changed. Install this version, then run: vrooli scenario mode --move-over --dry-run")
	// ErrNewerSettings: writing would stamp this older version on them and drop
	// what only the newer one checks.
	ErrNewerSettings = errors.New("these settings are from a newer Vrooli, and nothing was changed. Update Vrooli here first")
	// ErrNotInstalled: only the installed vrooli moves the settings, there and back.
	ErrNotInstalled = errors.New("only the installed vrooli can do this, and nothing was changed")
)

// BeforeModes is what the settings before 1.4.0 said about running apps.
type BeforeModes = coreset.OlderSettings

// ModeChange is one app's first mode, and why it gets that one.
type ModeChange struct {
	App  string `json:"app"`
	Mode Mode   `json:"mode"`
	Why  string `json:"why"`
}

// ModesMove is the record of the move. It is part of the document, so the
// modes and the record of where they came from are stored in one step.
type ModesMove struct {
	MovedAt string `json:"moved_at"`
	// Kept names the file with the document as it was. Empty: there was none.
	Kept    string       `json:"kept,omitempty"`
	Changes []ModeChange `json:"changes"`
}

// Identity links the registry effects to this exact migration. The backup
// name also distinguishes repeated moves within a single clock tick.
func (m ModesMove) Identity() string {
	return m.MovedAt + "/" + m.Kept
}

// readOlderSettings gives each app the mode that means what older settings say
// about it, until the move stores one.
func (d *Document) readOlderSettings(raw []byte) error {
	older, isOlder, err := coreset.ReadOlderSettings(raw)
	if err != nil || !isOlder {
		return err
	}
	d.Scenarios = map[string]ScenarioChoice{}
	for app, mode := range older.Modes() {
		d.Scenarios[app] = ScenarioChoice{Mode: Mode(mode)}
	}
	return nil
}

// readRaw reads the document as it is stored, or nil when there is none.
func (s *Service) readRaw(path string) ([]byte, error) {
	raw, err := s.readStateFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read operator state: %w", err)
	}
	return raw, nil
}

func olderSettings(raw []byte) (BeforeModes, bool, error) {
	if raw == nil {
		raw = []byte("{}")
	}
	return coreset.ReadOlderSettings(raw)
}

// newerThan compares two versions of three numbers. One that isn't is not newer:
// reading it says what is wrong.
func newerThan(a, b string) bool {
	numbers := func(version string) (n [3]int) {
		_, _ = fmt.Sscanf(version, "%d.%d.%d", &n[0], &n[1], &n[2])
		return n
	}
	x, y := numbers(a), numbers(b)
	return slices.Compare(x[:], y[:]) > 0
}

// refuseOtherVersion keeps every write but the move away from settings of an
// older or a newer version. The caller holds the file lock.
func (s *Service) refuseOtherVersion(path string) error {
	raw, err := s.readRaw(path)
	if err != nil {
		return err
	}
	if raw != nil {
		var stored struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(raw, &stored); err != nil {
			return fmt.Errorf("read the version of the settings: %w", err)
		}
		if newerThan(stored.Version, documentVersion) {
			return ErrNewerSettings
		}
	}
	if _, older, err := olderSettings(raw); err != nil {
		return err
	} else if older {
		return ErrOlderSettings
	}
	return nil
}

// ModeSource is a single atomic read of the settings used to prepare a move.
// The stamp is checked again under the writer lock, including for old programs
// that did not maintain a revision number.
type ModeSource struct {
	BeforeModes
	Legacy  bool
	Version string
	Moved   *ModesMove
	stamp   [sha256.Size]byte
}

func (s *Service) ReadBeforeModes(ctx context.Context) (ModeSource, error) {
	path, err := s.Path(ctx)
	if err != nil {
		return ModeSource{}, err
	}
	raw, err := s.readRaw(path)
	if err != nil {
		return ModeSource{}, err
	}
	doc := Default()
	if raw != nil {
		doc, err = decodeStoredDocument(raw)
		if err != nil {
			return ModeSource{}, err
		}
		if newerThan(doc.Version, documentVersion) {
			return ModeSource{}, ErrNewerSettings
		}
	}
	before, legacy, err := olderSettings(raw)
	if err != nil {
		return ModeSource{}, err
	}
	return ModeSource{BeforeModes: before, Legacy: legacy, Version: doc.Version, Moved: doc.ModesMove, stamp: sha256.Sum256(raw)}, nil
}

// NeedsMove reports whether the settings are still the older ones, so that
// every change is refused until the move.
func (s *Service) NeedsMove(ctx context.Context) (bool, error) {
	path, err := s.Path(ctx)
	if err != nil {
		return false, err
	}
	raw, err := s.readRaw(path)
	if err != nil {
		return false, err
	}
	_, older, err := olderSettings(raw)
	return older, err
}

// MoveNotice is the step a person still has to take, or "" when there is none.
func (s *Service) MoveNotice(ctx context.Context) string {
	needed, err := s.NeedsMove(ctx)
	if err != nil || !needed {
		return ""
	}
	return "One step is left: how your apps run is still stored in the older way, and until it is moved over no setting can be changed. To see the list: vrooli scenario mode --move-over --dry-run"
}

// AwaitsInstalledMove reports whether the settings need the move and this
// program may not make it, so that the installed one has to.
func (s *Service) AwaitsInstalledMove(ctx context.Context) (bool, error) {
	if needed, err := s.NeedsMove(ctx); err != nil || !needed {
		return false, err
	}
	allowed, err := s.mayMove()
	return !allowed, err
}

func (s *Service) mayMove() (bool, error) {
	if s.cfg.MayMove != nil {
		return s.cfg.MayMove()
	}
	return installed.OwnsUserHome()
}

// lockForMove takes both locks for a change only the installed vrooli may make.
func (s *Service) lockForMove(ctx context.Context) (path string, release func(), err error) {
	if allowed, err := s.mayMove(); err != nil {
		return "", nil, err
	} else if !allowed {
		return "", nil, ErrNotInstalled
	}
	if path, err = s.Path(ctx); err != nil {
		return "", nil, err
	}
	if err := s.lockContext(ctx); err != nil {
		return "", nil, err
	}
	releaseFile, err := s.acquireStateFileLock(ctx, path)
	if err != nil {
		s.lock.Unlock()
		return "", nil, err
	}
	return path, func() { releaseFile(); s.lock.Unlock() }, nil
}

// keepAside stores a replaced document under a name nothing has yet, and
// returns that name. The caller holds the file lock.
func (s *Service) keepAside(path, name string, raw []byte) (string, error) {
	name += "." + s.cfg.Now().UTC().Format(asideTimeLayout)
	for n := 1; ; n++ {
		file := name + ".json"
		if n > 1 {
			file = fmt.Sprintf("%s-%d.json", name, n)
		}
		target := filepath.Join(filepath.Dir(path), file)
		if _, err := os.Lstat(target); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("keep a copy of the settings: %w", err)
		}
		if err := s.writeStateFile(target, raw); err != nil {
			return "", fmt.Errorf("keep a copy of the settings: %w", err)
		}
		return file, nil
	}
}

// MoveToModes stores the planned modes and removes what they replace. It runs
// once. The settings lock spans the optional registry transaction so another
// writer cannot undo or edit the proposal while it is still being applied.
// A failed transaction leaves the registry unchanged.
func (s *Service) MoveToModes(ctx context.Context, source ModeSource, changes []ModeChange, apply func(Document) error) (Document, error) {
	path, release, err := s.lockForMove(ctx)
	if err != nil {
		return Document{}, err
	}
	defer release()
	raw, err := s.readRaw(path)
	if err != nil {
		return Document{}, err
	}
	if source.stamp != sha256.Sum256(raw) {
		return Document{}, ErrRevisionConflict
	}
	next := Default()
	if raw != nil {
		next, err = decodeStoredDocument(raw)
	}
	if err != nil {
		return Document{}, err
	}
	if next.ModesMove != nil {
		return Document{}, fmt.Errorf("%w on %s", ErrModesMoved, next.ModesMove.MovedAt)
	}
	_, older, err := olderSettings(raw)
	if err != nil {
		return Document{}, err
	}
	if older || next.Scenarios == nil {
		next.Scenarios = map[string]ScenarioChoice{} // nobody chose what was read from the older settings
	}
	for _, change := range changes {
		if next.AppMode(change.App) == "" {
			next.Scenarios[change.App] = ScenarioChoice{Mode: change.Mode}
		}
	}
	if changes == nil {
		changes = []ModeChange{}
	}
	for _, field := range oldSetupFields {
		delete(next.RawFields, field)
	}
	now := s.cfg.Now()
	next.ModesMove = &ModesMove{MovedAt: now.UTC().Format(time.RFC3339), Changes: changes}
	next.stamp(now)
	if err := s.validate(next); err != nil {
		return Document{}, err
	}
	if raw != nil {
		if next.ModesMove.Kept, err = s.keepAside(path, beforeModesFile, raw); err != nil {
			return Document{}, err
		}
	}
	if err := s.writeDocument(ctx, path, next); err != nil {
		return Document{}, err
	}
	if apply != nil {
		if err := apply(next); err != nil {
			if raw != nil {
				if restoreErr := s.writeStateFile(path, raw); restoreErr == nil {
					return Document{}, fmt.Errorf("apply running app preferences, previous settings restored: %w", err)
				} else {
					err = errors.Join(err, restoreErr)
				}
			}
			return Document{}, fmt.Errorf("running app preferences failed and the settings need recovery, run vrooli scenario mode --move-over --undo: %w", err)
		}
	}
	return next, nil
}

// UndoneMove is what an undo of the move did.
type UndoneMove struct {
	// Aside is the file with the settings as they were before the undo.
	Aside string `json:"aside"`
	// Lost are the modes people chose after the move. The older settings have
	// no place for them.
	Lost []ModeChange `json:"lost"`
}

// UndoModes takes back what the move changed: the modes go, and what they
// replaced comes back. Every other setting stays as it is now.
// A standalone undo restores the affected running apps before publishing the
// prior settings. A full rollback owns the registry and passes nil.
func (s *Service) UndoModes(ctx context.Context, restore func(ModesMove) error) (UndoneMove, error) {
	path, release, err := s.lockForMove(ctx)
	if err != nil {
		return UndoneMove{}, err
	}
	defer release()
	current, err := s.loadLocked(path)
	if err != nil {
		return UndoneMove{}, err
	}
	if current.ModesMove == nil {
		return UndoneMove{}, ErrModesNotMoved
	}
	raw, err := s.readRaw(path)
	if err != nil {
		return UndoneMove{}, err
	}
	var fields, kept map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return UndoneMove{}, fmt.Errorf("decode operator state: %w", err)
	}
	if name := current.ModesMove.Kept; name != "" {
		copied, err := s.readStateFile(filepath.Join(filepath.Dir(path), filepath.Base(name)))
		if err != nil {
			return UndoneMove{}, fmt.Errorf("read the copy of the older settings: %w", err)
		}
		if err := json.Unmarshal(copied, &kept); err != nil {
			return UndoneMove{}, fmt.Errorf("read the copy of the older settings: %w", err)
		}
	}
	delete(fields, appsField)
	delete(fields, modesMoveField)
	for _, field := range oldSetupFields {
		if _, written := fields[field]; !written && kept[field] != nil {
			fields[field] = kept[field]
		}
	}
	if sameCompletion(fields[completionField], kept[completionField]) {
		fields[completionField] = kept[completionField]
	}
	for _, field := range []string{"version", olderCoreField, olderScenariosField} {
		if value, ok := kept[field]; ok {
			fields[field] = value
		} else if field != "version" {
			delete(fields, field)
		}
	}
	if fields["updated_at"], err = json.Marshal(nextRevisionTimestamp(current.UpdatedAt, s.cfg.Now()).Format(time.RFC3339Nano)); err != nil {
		return UndoneMove{}, err
	}
	next, err := json.Marshal(fields)
	if err != nil {
		return UndoneMove{}, err
	}
	undone := UndoneMove{Lost: chosenSince(current)}
	aside, err := s.keepAside(path, afterModesFile, raw)
	if err != nil {
		return UndoneMove{}, err
	}
	undone.Aside = filepath.Join(filepath.Dir(path), aside)
	if restore != nil {
		if err := restore(*current.ModesMove); err != nil {
			return UndoneMove{}, fmt.Errorf("restore running app preferences before undoing settings: %w", err)
		}
	}
	if err := s.writeStateFile(path, append(next, '\n')); err != nil {
		return UndoneMove{}, fmt.Errorf("put the older settings back: %w", err)
	}
	return undone, nil
}

// chosenSince lists the modes that are not the ones the move gave.
func chosenSince(d Document) []ModeChange {
	given := map[string]Mode{}
	for _, change := range d.ModesMove.Changes {
		given[change.App] = change.Mode
	}
	lost := []ModeChange{}
	for app, choice := range d.Scenarios {
		if choice.Mode != "" && choice.Mode != given[app] {
			lost = append(lost, ModeChange{App: app, Mode: choice.Mode, Why: "it was chosen after the move"})
		}
	}
	sortByApp(lost)
	return lost
}

func sortByApp(changes []ModeChange) {
	slices.SortFunc(changes, func(a, b ModeChange) int { return strings.Compare(a.App, b.App) })
}

// AppFacts is what the move has to know about one app on this computer.
type AppFacts struct {
	App string
	// Locked apps need no mode: they are always on.
	Locked bool
	// KeptUp: it was kept running, by name or because such an app needs it.
	KeptUp bool
	// Running now. EverRan: it was started here at least once.
	Running, EverRan bool
}

// PlanModes preserves saved preferences. A running app can continue through
// the handoff without gaining a permanent restart policy. The owner reviews
// apps that could sleep before anything is applied.
func PlanModes(before BeforeModes, apps []AppFacts) []ModeChange {
	var out []ModeChange
	for _, app := range apps {
		change := ModeChange{App: app.App}
		switch {
		case app.Locked:
			continue
		case app.KeptUp:
			change.Mode, change.Why = ModeAlwaysOn, "it was kept running"
		case before.Restarted[app.App]:
			change.Mode, change.Why = ModeAlwaysOn, "it was set to restart by itself"
		case before.Off[app.App]:
			change.Mode, change.Why = ModePutAway, "it was turned off"
		case app.Running:
			change.Mode, change.Why = ModeWhenNeeded, "it is open without a saved restart preference"
		case app.EverRan:
			change.Mode, change.Why = ModeWhenNeeded, "it has run here before"
		default:
			continue
		}
		out = append(out, change)
	}
	sortByApp(out)
	return out
}

// oldSetupFields are what the old setup kept for itself. Nothing reads them any
// more, so the move leaves them out and its undo puts them back.
var oldSetupFields = []string{"active_profile", "drafts", "session"}

const completionField = "completion"

// sameCompletion reports whether two records are of one completion. The older
// one can say more: which gaps the old setup had accepted.
func sameCompletion(now, before json.RawMessage) bool {
	var a, b Completion
	return json.Unmarshal(now, &a) == nil && json.Unmarshal(before, &b) == nil && a == b && a != Completion{}
}
