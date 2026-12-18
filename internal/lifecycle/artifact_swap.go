package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"

	platform "github.com/vrooli/platform-go"
)

var (
	artifactStageLocks           sync.Map
	artifactStageLockWaitTimeout = tuning.SetupExtendedOperationTimeout()
	artifactAtomicReplace        = platform.AtomicReplace
	artifactRename               = os.Rename
	preservedArtifactStageRoots  sync.Map
)

type artifactStageTarget struct {
	Path      string
	Directory bool
}

type artifactPublication struct {
	Staged string
	Target string
}

type artifactBundleStage struct {
	roots    map[string]string
	cleanup  []func()
	paths    map[string]string
	journal  string
	approved []string
	closed   bool
}

type artifactBundlePointer struct {
	Journal string   `json:"journal"`
	Targets []string `json:"approved_targets"`
	Roots   []string `json:"roots"`
}

type artifactBundleJournal struct {
	Version int                    `json:"version"`
	Phase   string                 `json:"phase"`
	Roots   []string               `json:"roots"`
	Members []artifactBundleMember `json:"members"`
}

type artifactBundleMember struct {
	Target   string `json:"target"`
	Staged   string `json:"staged"`
	Backup   string `json:"backup"`
	HadPrior bool   `json:"had_prior"`
	State    string `json:"state"`
}

const (
	artifactStagePrefix       = ".vrooli-artifact-stage-"
	artifactBundleLinkName    = ".vrooli-artifact-bundle-link.json"
	artifactBundleJournalName = ".vrooli-artifact-bundle-journal.json"
	artifactBundleLeaseName   = ".vrooli-artifact-stage-active.lock"
)

func stageArtifactBundle(targets []artifactStageTarget) (*artifactBundleStage, error) {
	canonicalTargets := make([]artifactStageTarget, 0, len(targets))
	parents := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if strings.TrimSpace(target.Path) == "" {
			return nil, errors.New("artifact bundle target path is required")
		}
		absolute, err := filepath.Abs(target.Path)
		if err != nil {
			return nil, fmt.Errorf("resolve artifact bundle target %s: %w", target.Path, err)
		}
		target.Path = filepath.Clean(absolute)
		canonicalTargets = append(canonicalTargets, target)
		parents[filepath.Clean(filepath.Dir(target.Path))] = struct{}{}
	}
	orderedParents := make([]string, 0, len(parents))
	for parent := range parents {
		orderedParents = append(orderedParents, parent)
	}
	sort.Strings(orderedParents)
	bundle := &artifactBundleStage{roots: make(map[string]string, len(parents)), paths: make(map[string]string, len(targets))}
	for _, parent := range orderedParents {
		if err := os.MkdirAll(parent, tuning.PermDir); err != nil {
			bundle.Close()
			return nil, fmt.Errorf("prepare artifact bundle parent %s: %w", parent, err)
		}
		root, _, cleanup, unlockParent, err := stageArtifactWithLease(filepath.Join(parent, ".bundle-owner"), false)
		if err != nil {
			bundle.Close()
			return nil, fmt.Errorf("stage artifact bundle parent %s: %w", parent, err)
		}
		bundle.roots[parent] = root
		bundle.cleanup = append(bundle.cleanup, cleanup)
		unlockParent()
	}
	for _, target := range canonicalTargets {
		parent := filepath.Clean(filepath.Dir(target.Path))
		root := bundle.roots[parent]
		stageParent := filepath.Join(root, "outputs")
		if err := os.MkdirAll(stageParent, tuning.PermDir); err != nil {
			bundle.Close()
			return nil, fmt.Errorf("prepare staged output for %s: %w", target.Path, err)
		}
		if target.Directory {
			staged := filepath.Join(stageParent, filepath.Base(target.Path))
			if err := os.MkdirAll(staged, tuning.PermDir); err != nil {
				bundle.Close()
				return nil, fmt.Errorf("prepare staged directory for %s: %w", target.Path, err)
			}
			bundle.paths[filepath.Clean(target.Path)] = staged
		} else {
			bundle.paths[filepath.Clean(target.Path)] = filepath.Join(stageParent, filepath.Base(target.Path))
		}
	}
	if len(orderedParents) > 0 {
		bundle.journal = filepath.Join(bundle.roots[orderedParents[0]], artifactBundleJournalName)
		for target := range bundle.paths {
			bundle.approved = append(bundle.approved, target)
		}
		sort.Strings(bundle.approved)
		var roots []string
		for _, root := range bundle.roots {
			roots = append(roots, root)
		}
		sort.Strings(roots)
		for _, root := range bundle.roots {
			if err := writeArtifactBundlePointer(root, bundle.journal, bundle.approved, roots); err != nil {
				bundle.Close()
				return nil, fmt.Errorf("write artifact bundle recovery pointer: %w", err)
			}
		}
	}
	return bundle, nil
}

func (bundle *artifactBundleStage) StagedPath(target string) (string, bool) {
	if bundle == nil {
		return "", false
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		return "", false
	}
	path, ok := bundle.paths[filepath.Clean(absolute)]
	return path, ok
}

func (bundle *artifactBundleStage) Close() {
	if bundle == nil || bundle.closed {
		return
	}
	bundle.closed = true
	for index := len(bundle.cleanup) - 1; index >= 0; index-- {
		bundle.cleanup[index]()
	}
}

func (bundle *artifactBundleStage) Commit(publications []artifactPublication) error {
	if bundle == nil || bundle.closed {
		return errors.New("artifact bundle stage is unavailable")
	}
	unlock, err := lockArtifactParents(bundle.roots)
	if err != nil {
		return fmt.Errorf("lock artifact bundle publication parents: %w", err)
	}
	defer unlock()
	journal := artifactBundleJournal{Version: 1, Phase: "publishing"}
	for _, root := range bundle.roots {
		journal.Roots = append(journal.Roots, root)
	}
	sort.Strings(journal.Roots)
	for index, publication := range publications {
		if strings.TrimSpace(publication.Staged) == "" || strings.TrimSpace(publication.Target) == "" {
			return fmt.Errorf("artifact bundle member %d requires staged and target paths", index)
		}
		var absErr error
		publication.Target, absErr = filepath.Abs(publication.Target)
		if absErr != nil {
			return fmt.Errorf("resolve artifact bundle target %s: %w", publication.Target, absErr)
		}
		publication.Staged, absErr = filepath.Abs(publication.Staged)
		if absErr != nil {
			return fmt.Errorf("resolve staged artifact bundle member: %w", absErr)
		}
		parent := filepath.Clean(filepath.Dir(publication.Target))
		root := bundle.roots[parent]
		if root == "" {
			return fmt.Errorf("artifact bundle target %s has no stage owner", publication.Target)
		}
		if _, err := os.Lstat(publication.Staged); err != nil {
			return fmt.Errorf("inspect staged artifact bundle member %s: %w", publication.Staged, err)
		}
		_, statErr := os.Lstat(publication.Target)
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("inspect prior artifact bundle member %s: %w", publication.Target, statErr)
		}
		journal.Members = append(journal.Members, artifactBundleMember{
			Target: publication.Target, Staged: publication.Staged,
			Backup:   filepath.Join(root, "rollback", fmt.Sprintf("member-%04d", index)),
			HadPrior: statErr == nil, State: "planned",
		})
	}
	if err := validateArtifactBundleJournal(bundle.journal, journal, bundle.approved); err != nil {
		return fmt.Errorf("validate artifact bundle intent: %w", err)
	}
	if err := writeArtifactBundleJournal(bundle.journal, journal); err != nil {
		return fmt.Errorf("write artifact bundle intent: %w", err)
	}
	var commitErr error
	for index := range journal.Members {
		member := &journal.Members[index]
		if member.HadPrior {
			member.State = "backup-intent"
			if err := writeArtifactBundleJournal(bundle.journal, journal); err != nil {
				commitErr = fmt.Errorf("record rollback intent for %s: %w", member.Target, err)
				break
			}
			if err := os.MkdirAll(filepath.Dir(member.Backup), tuning.PermDir); err != nil {
				commitErr = fmt.Errorf("prepare rollback for %s: %w", member.Target, err)
				break
			}
			if err := artifactRename(member.Target, member.Backup); err != nil {
				commitErr = fmt.Errorf("retain prior artifact bundle member %s: %w", member.Target, err)
				break
			}
			member.State = "backed-up"
		}
		member.State = "publish-intent"
		if err := writeArtifactBundleJournal(bundle.journal, journal); err != nil {
			commitErr = fmt.Errorf("record publish intent for %s: %w", member.Target, err)
			break
		}
		if err := artifactAtomicReplace(member.Staged, member.Target); err != nil {
			commitErr = fmt.Errorf("publish artifact bundle member %s: %w", member.Target, err)
			break
		}
		member.State = "published"
		if err := writeArtifactBundleJournal(bundle.journal, journal); err != nil {
			commitErr = fmt.Errorf("record published member %s: %w", member.Target, err)
			break
		}
	}
	if commitErr != nil {
		if err := recoverArtifactBundleJournal(bundle.journal, bundle.approved); err != nil {
			bundle.preserveRoots()
			return errors.Join(commitErr, fmt.Errorf("artifact bundle rollback failed; journal retained at %s: %w", bundle.journal, err))
		}
		return commitErr
	}
	journal.Phase = "committed"
	if err := writeArtifactBundleJournal(bundle.journal, journal); err != nil {
		if recoverErr := recoverArtifactBundleJournal(bundle.journal, bundle.approved); recoverErr != nil {
			bundle.preserveRoots()
			return errors.Join(fmt.Errorf("record committed artifact bundle: %w", err), recoverErr)
		}
		return fmt.Errorf("record committed artifact bundle: %w", err)
	}
	return nil
}

func (bundle *artifactBundleStage) preserveRoots() {
	if bundle == nil || bundle.closed {
		return
	}
	for _, root := range bundle.roots {
		preservedArtifactStageRoots.Store(filepath.Clean(root), struct{}{})
	}
	bundle.Close()
}

func writeArtifactBundlePointer(root, journal string, targets, roots []string) error {
	data, err := json.Marshal(artifactBundlePointer{Journal: journal, Targets: append([]string(nil), targets...), Roots: append([]string(nil), roots...)})
	if err != nil {
		return err
	}
	return writeDurableFile(filepath.Join(root, artifactBundleLinkName), data)
}

func writeArtifactBundleJournal(path string, journal artifactBundleJournal) error {
	data, err := json.Marshal(journal)
	if err != nil {
		return err
	}
	return writeDurableFile(path, data)
}

func writeDurableFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".bundle-journal-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return err
	}
	if directory, err := os.Open(filepath.Dir(path)); err == nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	return nil
}

func recoverArtifactBundleJournal(path string, approvedTargets []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var journal artifactBundleJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return fmt.Errorf("decode artifact bundle journal %s: %w", path, err)
	}
	if journal.Version != 1 {
		return fmt.Errorf("unsupported artifact bundle journal version %d", journal.Version)
	}
	if err := validateArtifactBundleJournal(path, journal, approvedTargets); err != nil {
		return err
	}
	if journal.Phase == "committed" || journal.Phase == "rolled-back" || journal.Phase == "staged" {
		return nil
	}
	var recoveryErrs []error
	for index := len(journal.Members) - 1; index >= 0; index-- {
		member := journal.Members[index]
		if _, err := os.Lstat(member.Backup); err == nil {
			if err := os.RemoveAll(member.Target); err != nil {
				recoveryErrs = append(recoveryErrs, fmt.Errorf("remove interrupted publication %s: %w", member.Target, err))
				continue
			}
			if err := artifactRename(member.Backup, member.Target); err != nil {
				recoveryErrs = append(recoveryErrs, fmt.Errorf("restore %s from bundle backup: %w", member.Target, err))
			}
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			recoveryErrs = append(recoveryErrs, fmt.Errorf("inspect bundle backup %s: %w", member.Backup, err))
			continue
		}
		if !member.HadPrior && (member.State == "publish-intent" || member.State == "published") {
			if err := os.RemoveAll(member.Target); err != nil {
				recoveryErrs = append(recoveryErrs, fmt.Errorf("remove interrupted new publication %s: %w", member.Target, err))
			}
		}
	}
	if len(recoveryErrs) > 0 {
		return errors.Join(recoveryErrs...)
	}
	journal.Phase = "rolled-back"
	return writeArtifactBundleJournal(path, journal)
}

func validateArtifactBundleJournal(path string, journal artifactBundleJournal, approvedTargets []string) error {
	path, err := filepath.Abs(path)
	if err != nil || filepath.Base(path) != artifactBundleJournalName {
		return errors.New("artifact bundle journal path is invalid")
	}
	roots := make(map[string]struct{}, len(journal.Roots))
	for _, root := range journal.Roots {
		absolute, err := filepath.Abs(root)
		if err != nil || absolute != filepath.Clean(root) || !strings.HasPrefix(filepath.Base(absolute), artifactStagePrefix) {
			return fmt.Errorf("artifact bundle journal contains invalid stage root %q", root)
		}
		if _, duplicate := roots[absolute]; duplicate {
			return fmt.Errorf("artifact bundle journal repeats stage root %s", absolute)
		}
		roots[absolute] = struct{}{}
	}
	if !pathInAnyArtifactStage(path, journal.Roots) {
		return errors.New("artifact bundle journal is outside its stage roots")
	}
	allowed := make(map[string]struct{}, len(approvedTargets))
	for _, target := range approvedTargets {
		absolute, err := filepath.Abs(target)
		if err != nil {
			return fmt.Errorf("invalid approved artifact target %q", target)
		}
		allowed[filepath.Clean(absolute)] = struct{}{}
	}
	seen := make(map[string]struct{}, len(journal.Members))
	for index, member := range journal.Members {
		target, err := filepath.Abs(member.Target)
		if err != nil || target != filepath.Clean(member.Target) {
			return fmt.Errorf("artifact bundle target %q is not canonical and absolute", member.Target)
		}
		if _, ok := allowed[target]; !ok {
			return fmt.Errorf("artifact bundle target %s is not in the approved target manifest", target)
		}
		if _, duplicate := seen[target]; duplicate {
			return fmt.Errorf("artifact bundle repeats target %s", target)
		}
		seen[target] = struct{}{}
		staged, err := filepath.Abs(member.Staged)
		if err != nil || staged != filepath.Clean(member.Staged) {
			return fmt.Errorf("artifact bundle staged path %q is invalid", member.Staged)
		}
		backup, err := filepath.Abs(member.Backup)
		if err != nil || backup != filepath.Clean(member.Backup) || !pathInAnyArtifactStage(backup, journal.Roots) {
			return fmt.Errorf("artifact bundle backup %q escapes its stage roots", member.Backup)
		}
		if filepath.Base(backup) != fmt.Sprintf("member-%04d", index) || filepath.Base(filepath.Dir(backup)) != "rollback" {
			return fmt.Errorf("artifact bundle backup path %s is not an expected member path", backup)
		}
		validStage := false
		for _, root := range journal.Roots {
			relative, relErr := filepath.Rel(root, staged)
			if relErr != nil || !filepath.IsLocal(relative) {
				continue
			}
			if filepath.Dir(relative) != "outputs" || filepath.Base(relative) != filepath.Base(target) || filepath.Dir(target) != filepath.Dir(root) {
				continue
			}
			validStage = true
			break
		}
		if !validStage {
			return fmt.Errorf("artifact bundle member %s does not match its expected stage parent and output path", target)
		}
		switch member.State {
		case "planned", "backup-intent", "backed-up", "publish-intent", "published":
		default:
			return fmt.Errorf("artifact bundle member %s has invalid state %q", target, member.State)
		}
	}
	if len(seen) != len(allowed) {
		return errors.New("artifact bundle journal member set does not match its approved target manifest")
	}
	for target := range allowed {
		if _, exists := seen[target]; !exists {
			return fmt.Errorf("artifact bundle journal omits approved target %s", target)
		}
	}
	return nil
}

func pathInAnyArtifactStage(path string, roots []string) bool {
	for _, root := range roots {
		relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
		if err == nil && filepath.IsLocal(relative) {
			return true
		}
	}
	return false
}

func stageArtifact(target string, directory bool) (stageRoot, staged string, cleanup func(), err error) {
	parent := filepath.Dir(target)
	parentRelease, err := lockArtifactParent(parent)
	if err != nil {
		return "", "", func() {}, err
	}
	// removeStage is a local, not the named result: a closure over the named
	// result would call itself once the result is assigned.
	stageRoot, staged, removeStage, err := createArtifactStage(parent, target, directory)
	if err != nil {
		parentRelease()
		return "", "", func() {}, err
	}
	return stageRoot, staged, func() { removeStage(); parentRelease() }, nil
}

func stageArtifactWithLease(target string, directory bool) (stageRoot, staged string, cleanup, unlockParent func(), err error) {
	parent := filepath.Dir(target)
	unlockParent, err = lockArtifactParent(parent)
	if err != nil {
		return "", "", func() {}, func() {}, err
	}
	stageRoot, staged, cleanup, err = createArtifactStage(parent, target, directory)
	if err != nil {
		unlockParent()
		return "", "", func() {}, func() {}, err
	}
	leaseFile, err := os.OpenFile(filepath.Join(stageRoot, artifactBundleLeaseName), os.O_RDWR|os.O_CREATE, tuning.PermFile)
	if err != nil {
		cleanup()
		unlockParent()
		return "", "", func() {}, func() {}, err
	}
	releaseLease, err := lockFileFn(leaseFile, true)
	if err != nil {
		_ = leaseFile.Close()
		cleanup()
		unlockParent()
		return "", "", func() {}, func() {}, err
	}
	cleanup = func() {
		releaseLease()
		_ = leaseFile.Close()
		if _, preserve := preservedArtifactStageRoots.LoadAndDelete(filepath.Clean(stageRoot)); !preserve {
			_ = os.RemoveAll(stageRoot)
		}
	}
	return stageRoot, staged, cleanup, unlockParent, nil
}

func lockArtifactParent(parent string) (func(), error) {
	lock := artifactStageLock(parent)
	lock.Lock()
	fileLockPath := filepath.Join(parent, ".vrooli-artifact-stage.lock")
	fileLock, err := os.OpenFile(fileLockPath, os.O_RDWR|os.O_CREATE, tuning.PermFile)
	if err != nil {
		lock.Unlock()
		return func() {}, err
	}
	var releaseFile func()
	if err := AwaitContext(context.Background(), AwaitClock{Now: time.Now, Sleep: time.Sleep}, AwaitPolicy{Timeout: artifactStageLockWaitTimeout, Interval: tuning.FastHealthPollInterval()}, func() (bool, error) {
		releaseFile, err = lockFileFn(fileLock, true)
		if errors.Is(err, platform.ErrLockUnavailable) {
			return false, nil
		}
		return err == nil, err
	}); err != nil {
		_ = fileLock.Close()
		lock.Unlock()
		return func() {}, err
	}
	var released bool
	return func() {
		if released {
			return
		}
		released = true
		if releaseFile != nil {
			releaseFile()
		}
		_ = fileLock.Close()
		lock.Unlock()
	}, nil
}

func createArtifactStage(parent, target string, directory bool) (stageRoot, staged string, cleanup func(), err error) {
	if err := reapArtifactStages(parent); err != nil {
		return "", "", func() {}, err
	}
	stageRoot, err = os.MkdirTemp(parent, artifactStagePrefix)
	if err != nil {
		return "", "", func() {}, err
	}
	cleanup = func() {
		if _, preserve := preservedArtifactStageRoots.LoadAndDelete(filepath.Clean(stageRoot)); !preserve {
			_ = os.RemoveAll(stageRoot)
		}
	}
	if directory {
		return stageRoot, stageRoot, cleanup, nil
	}
	return stageRoot, filepath.Join(stageRoot, filepath.Base(target)), cleanup, nil
}

func lockArtifactParents(roots map[string]string) (func(), error) {
	parents := make([]string, 0, len(roots))
	for parent := range roots {
		parents = append(parents, parent)
	}
	sort.Strings(parents)
	var unlocks []func()
	for _, parent := range parents {
		unlock, err := lockArtifactParent(parent)
		if err != nil {
			for index := len(unlocks) - 1; index >= 0; index-- {
				unlocks[index]()
			}
			return func() {}, err
		}
		unlocks = append(unlocks, unlock)
	}
	return func() {
		for index := len(unlocks) - 1; index >= 0; index-- {
			unlocks[index]()
		}
	}, nil
}

func artifactStageLock(parent string) *sync.Mutex {
	if existing, ok := artifactStageLocks.Load(parent); ok {
		return existing.(*sync.Mutex)
	}
	created := &sync.Mutex{}
	actual, _ := artifactStageLocks.LoadOrStore(parent, created)
	return actual.(*sync.Mutex)
}

// reapArtifactStages removes abandoned staging directories left by a process
// that was interrupted before its deferred cleanup ran. Only the exact
// lifecycle-owned prefix is eligible; ordinary sibling directories are never
// touched.
func reapArtifactStages(parent string) error {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), artifactStagePrefix) {
			continue
		}
		stageRoot := filepath.Join(parent, entry.Name())
		leasePath := filepath.Join(stageRoot, artifactBundleLeaseName)
		leaseFile, leaseErr := os.OpenFile(leasePath, os.O_RDWR, tuning.PermFile)
		var releaseLease func()
		if leaseErr == nil {
			releaseLease, leaseErr = lockFileFn(leaseFile, true)
			if errors.Is(leaseErr, platform.ErrLockUnavailable) {
				_ = leaseFile.Close()
				continue
			}
			if leaseErr != nil {
				_ = leaseFile.Close()
				return fmt.Errorf("lock abandoned artifact stage %s: %w", entry.Name(), leaseErr)
			}
		} else if !errors.Is(leaseErr, os.ErrNotExist) {
			return fmt.Errorf("inspect artifact stage lease %s: %w", entry.Name(), leaseErr)
		}
		if err := recoverAbandonedArtifactBundle(stageRoot); err != nil {
			if releaseLease != nil {
				releaseLease()
				_ = leaseFile.Close()
			}
			return fmt.Errorf("recover abandoned artifact bundle %s: %w", entry.Name(), err)
		}
		if _, err := os.Stat(stageRoot); errors.Is(err, os.ErrNotExist) {
			if releaseLease != nil {
				releaseLease()
				_ = leaseFile.Close()
			}
			continue
		}
		if releaseLease != nil {
			releaseLease()
			_ = leaseFile.Close()
		}
		if err := os.RemoveAll(stageRoot); err != nil {
			return fmt.Errorf("reap abandoned artifact stage %s: %w", entry.Name(), err)
		}
	}
	return nil
}

func recoverAbandonedArtifactBundle(stageRoot string) error {
	stageRoot, err := filepath.Abs(stageRoot)
	if err != nil || filepath.Clean(stageRoot) != stageRoot || !strings.HasPrefix(filepath.Base(stageRoot), artifactStagePrefix) {
		return errors.New("artifact bundle stage root is not canonical")
	}
	rootInfo, err := os.Lstat(stageRoot)
	if err != nil {
		return err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("artifact bundle stage root is not a real directory")
	}
	pointerPath := filepath.Join(stageRoot, artifactBundleLinkName)
	data, err := os.ReadFile(pointerPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var pointer artifactBundlePointer
	if err := json.Unmarshal(data, &pointer); err != nil {
		return fmt.Errorf("decode recovery pointer: %w", err)
	}
	journalPath := pointer.Journal
	if !filepath.IsAbs(journalPath) || filepath.Clean(journalPath) != journalPath || filepath.Base(journalPath) != artifactBundleJournalName {
		return errors.New("artifact bundle recovery pointer has invalid journal path")
	}
	if !pathInAnyArtifactStage(journalPath, pointer.Roots) {
		return errors.New("artifact bundle recovery pointer journal escapes its declared stage roots")
	}
	journalBytes, err := os.ReadFile(journalPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var pending artifactBundleJournal
	if err := json.Unmarshal(journalBytes, &pending); err != nil {
		return fmt.Errorf("decode referenced artifact bundle journal: %w", err)
	}
	currentRootFound := false
	if !sameArtifactStrings(pointer.Roots, pending.Roots) {
		return errors.New("artifact bundle pointer roots do not match the recovery journal")
	}
	for _, root := range pending.Roots {
		if filepath.Clean(root) == filepath.Clean(stageRoot) {
			currentRootFound = true
		}
	}
	if !currentRootFound {
		return errors.New("artifact bundle pointer root is not in the referenced journal")
	}
	for _, root := range pending.Roots {
		rootInfo, statErr := os.Lstat(root)
		if statErr != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 || filepath.Dir(root) != filepath.Dir(stageRoot) && !containsArtifactTargetParent(pointer.Targets, filepath.Dir(root)) {
			return fmt.Errorf("artifact bundle referenced stage root %s is not an approved publication parent", root)
		}
		otherPointerPath := filepath.Join(root, artifactBundleLinkName)
		otherData, readErr := os.ReadFile(otherPointerPath)
		if readErr != nil {
			return fmt.Errorf("read artifact bundle root manifest %s: %w", root, readErr)
		}
		var other artifactBundlePointer
		if json.Unmarshal(otherData, &other) != nil || filepath.Clean(other.Journal) != journalPath || !sameArtifactTargets(other.Targets, pointer.Targets) || !sameArtifactStrings(other.Roots, pending.Roots) {
			return fmt.Errorf("artifact bundle root manifest %s does not match the recovery pointer", root)
		}
	}
	if err := validateArtifactBundleJournal(journalPath, pending, pointer.Targets); err != nil {
		return fmt.Errorf("validate referenced artifact bundle journal: %w", err)
	}
	if err := recoverArtifactBundleJournal(journalPath, pointer.Targets); err != nil {
		return err
	}
	data, err = os.ReadFile(journalPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var journal artifactBundleJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return err
	}
	if journal.Phase != "rolled-back" && journal.Phase != "committed" && journal.Phase != "staged" {
		return fmt.Errorf("artifact bundle recovery left phase %q", journal.Phase)
	}
	for _, root := range journal.Roots {
		clean := filepath.Clean(root)
		if !filepath.IsAbs(clean) || !strings.HasPrefix(filepath.Base(clean), artifactStagePrefix) {
			return fmt.Errorf("artifact bundle journal contains invalid stage root %q", root)
		}
		if err := os.RemoveAll(clean); err != nil {
			return fmt.Errorf("remove recovered stage root %s: %w", clean, err)
		}
	}
	return nil
}

func containsArtifactTargetParent(targets []string, parent string) bool {
	for _, target := range targets {
		if filepath.Dir(target) == parent {
			return true
		}
	}
	return false
}

func sameArtifactTargets(left, right []string) bool {
	return sameArtifactStrings(left, right)
}

func sameArtifactStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	leftCopy := append([]string(nil), left...)
	rightCopy := append([]string(nil), right...)
	sort.Strings(leftCopy)
	sort.Strings(rightCopy)
	for index := range leftCopy {
		if leftCopy[index] != rightCopy[index] {
			return false
		}
	}
	return true
}

func swapArtifact(staged, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), tuning.PermDir); err != nil {
		return err
	}
	if err := platform.AtomicReplace(staged, target); err != nil {
		return fmt.Errorf("atomic artifact replace %s: %w", target, err)
	}
	return nil
}
