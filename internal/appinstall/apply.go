package appinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/binaryfetch"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/config"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
)

const (
	entryTimeout  = 30 * time.Second
	packageName   = "package.tar.gz"
	treeName      = "tree"
	returnTimeout = 5 * time.Minute
)

// change is one plan being carried out.
type change struct {
	*Apps
	view
	plan   Plan
	report func(Progress)
}

// Apply implements Operator.
func (a *Apps) Apply(ctx context.Context, wish Wish, digest string, report func(Progress)) (out Outcome, err error) {
	defer func() { err = retryWhenClosed(err) }()
	if a.runtime == nil {
		return Outcome{}, errNoRuntime
	}
	if !repocontract.IsScenarioSlug(wish.App) {
		return Outcome{}, fmt.Errorf("%q is not the id of an app", wish.App)
	}
	data := a.dataOf(wish.App)
	if a.bundled {
		release, err := data.AdmitDesktop(ctx)
		if err != nil {
			return Outcome{}, whenFull(err)
		}
		defer release()
	}
	unlock, err := data.Lock(ctx)
	if err != nil {
		return Outcome{}, whenFull(err)
	}
	defer unlock()
	if err := a.recoverApp(ctx, wish.App, appdata.WhyCutOff); err != nil {
		if !wish.onlyRemoves() || !errors.As(err, new(appdata.Refusal)) {
			return Outcome{}, whenFull(err)
		}
		// An earlier change can't be taken back now. The app can still go, when
		// both what is there and the copy from before that change stay.
		if err := a.leaveBoth(wish.App); err != nil {
			return Outcome{}, err
		}
	}
	plan, v, err := a.plan(ctx, wish, digest)
	if err != nil {
		return Outcome{}, err
	}
	if plan.Digest != digest {
		return Outcome{}, ErrPlanChanged
	}
	if plan.Blocked != "" {
		return Outcome{}, fmt.Errorf("%w: %s", ErrBlocked, plan.Blocked)
	}
	if a.bundled && plan.To != nil {
		if err := data.ClaimDesktop(plan.To.Publisher); err != nil {
			return Outcome{}, whenFull(err)
		}
	}
	if report == nil {
		report = func(Progress) {}
	}
	c := &change{Apps: a, view: v, plan: plan, report: report}
	switch wish.Action {
	case ActionRemove:
		if wish.Release != "" {
			return c.removeAside(ctx)
		}
		if wish.DeleteCopy != "" {
			return c.removeDataCopy(ctx)
		}
		return c.remove(ctx)
	case ActionReset:
		return c.reset(ctx)
	case ActionGoBack:
		target, err := v.folder.release(plan.To.ID)
		if err != nil {
			return Outcome{}, err
		}
		if err := c.provide(ctx, target); err != nil {
			return Outcome{}, err
		}
		return c.trial(ctx, target)
	default:
		next, err := c.fetch(ctx)
		if err == nil {
			err = c.provide(ctx, next)
		}
		if err != nil {
			if swept := v.folder.sweep(ctx); swept != nil {
				return Outcome{}, errors.Join(plain(err), swept)
			}
			return Outcome{}, plain(err)
		}
		return c.trial(ctx, next)
	}
}

// provide gets what next needs beside it, while the one that is there still
// runs. Nothing has changed yet when that fails.
func (c *change) provide(ctx context.Context, next *placed) error {
	needs, err := c.runtime.Missing(ctx, next.entry.Manifest)
	if err != nil {
		return err
	}
	var names []string
	var downloads []Need
	for _, need := range needs {
		if need.Required {
			if !need.Brought || !slices.Contains(c.downloads, need) {
				return ErrPlanChanged
			}
			names = append(names, need.Name)
			downloads = append(downloads, need)
		}
	}
	if len(names) == 0 {
		return nil
	}
	c.say(StepDownload, fmt.Sprintf("Getting %s too.", list(names)))
	if err := c.runtime.Provide(ctx, next.entry.Manifest, downloads); err != nil {
		if errors.Is(err, ErrPlanChanged) {
			return err
		}
		sentence := fmt.Sprintf("This app needs %s, and that could not be fetched. Nothing was changed. Check that this computer has the internet, then try again.", list(names))
		if errors.Is(err, syscall.ENOSPC) {
			sentence = fmt.Sprintf("There is not enough room on the disk for %s, which this app needs. Nothing was changed.", list(names))
		}
		return &DetailError{Sentence: appdata.Refusal(sentence), Detail: err}
	}
	c.step("needs fetched")
	return nil
}

func (w Wish) onlyRemoves() bool {
	return w == Wish{Action: ActionRemove, App: w.App}
}

func (a *Apps) leaveBoth(app string) error {
	data := a.dataOf(app)
	try, found, err := data.ReadTry()
	if err != nil || !found {
		return err
	}
	return data.Leave(try.Before)
}

func (c *change) say(step Step, sentence string) {
	c.report(Progress{App: c.ID, Step: step, Sentence: sentence})
}

// fetch puts the offered release beside the one that runs. Nothing uses it yet.
func (c *change) fetch(ctx context.Context) (*placed, error) {
	id := c.plan.To.ID
	// It is still here when a person went back from it earlier.
	if c.folder.has(id) {
		changed, err := c.folder.mine(ctx, id)
		if err != nil {
			return nil, err
		}
		if changed > 0 {
			return nil, errors.New("the files of that release were changed on this computer, so it is not replaced")
		}
		return c.folder.release(id)
	}
	signed := c.signed // The plan read it, because the release is not here.
	if signed == nil {
		return nil, ErrPlanChanged
	}
	if c.source != nil {
		if c.plan.To.SourceKind != c.source.kind || c.plan.To.SourceFingerprint != c.source.fingerprint {
			return nil, ErrPlanChanged
		}
	}
	if _, err := config.EnsureOwnedDir(c.folder.dir); err != nil {
		return nil, err
	}
	incoming, err := os.MkdirTemp(c.folder.dir, incomingPrefix)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(incoming)
	c.step("incoming folder made")
	archive := filepath.Join(incoming, packageName)
	if c.plan.To.Included {
		if !c.catalog.Qualified(signed.Entry.SHA256) {
			return nil, ErrPlanChanged
		}
		archive = filepath.Join(c.root, "packages", signed.Entry.SHA256+".tar.gz")
	} else if c.source != nil {
		if c.source.kind == SourceLocalFile {
			if err := c.copySourceArchive(ctx, archive); err != nil {
				return nil, err
			}
		} else if err := c.downloadSourceArchive(ctx, archive); err != nil {
			return nil, err
		}
		c.step("downloaded")
	} else {
		if err := c.download(ctx, signed.Entry, archive); err != nil {
			return nil, err
		}
		c.step("downloaded")
	}
	c.say(StepCheck, "Checking it.")
	tree := filepath.Join(incoming, treeName)
	if err := signed.Entry.Unpack(ctx, archive, tree); err != nil {
		return nil, fmt.Errorf("the download was refused: %w", err)
	}
	if err := appdata.SyncTree(tree); err != nil {
		return nil, err
	}
	c.step("unpacked")
	if err := c.folder.dropRelease(id); err != nil {
		return nil, err
	}
	if err := writeJSON(c.folder.path(id+entrySuffix), signed); err != nil {
		return nil, err
	}
	c.step("entry written")
	if c.source != nil {
		record := sourceRecord{Kind: c.source.kind, Fingerprint: c.source.fingerprint, EntrySHA256: signed.Entry.SHA256}
		if err := c.folder.writeProvenance(id, record); err != nil {
			return nil, err
		}
		c.step("source recorded")
	}
	if err := c.folder.writeFiles(ctx, id, tree); err != nil {
		return nil, err
	}
	c.step("files listed")
	if err := config.PublishOwnedDirectory(tree, c.folder.path(id)); err != nil {
		return nil, err
	}
	c.step("release placed")
	return c.folder.release(id)
}

// fetchEntry gets the package's signed description and holds it against both
// the key and the list.
func (a *Apps) fetchEntry(ctx context.Context, v view) (component.SignedEntry, error) {
	var signed component.SignedEntry
	if a.catalog.Included(v.offered.GetSha256()) {
		if !a.catalog.Qualified(v.offered.GetSha256()) {
			return signed, appdata.Refusal("The included package has not passed a startup check on this system.")
		}
		return a.catalog.Entry(v.offered.GetSha256())
	}
	ctx, cancel := context.WithTimeout(ctx, entryTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, v.offered.GetEntryUrl(), nil)
	if err != nil {
		return signed, err
	}
	response, err := a.http.Do(request)
	if err != nil {
		return signed, &DetailError{Sentence: "The website does not answer right now, so nobody can say what this app needs. Try again later.", Detail: err}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return signed, &DetailError{Sentence: "The website does not have this app right now. Try again later.", Detail: errors.New(response.Status)}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxEntryBytes+1))
	if err != nil {
		return signed, &DetailError{Sentence: "The website does not answer right now, so nobody can say what this app needs. Try again later.", Detail: err}
	}
	if len(data) > maxEntryBytes || json.Unmarshal(data, &signed) != nil {
		return signed, appdata.Refusal("The website's description of this app is damaged. Try again later.")
	}
	if err := signed.Verify(string(a.key)); err != nil {
		return signed, &DetailError{Sentence: "This app is not signed with the right key, so it was refused.", Detail: err}
	}
	if err := offers.MatchesEntry(v.listed, v.offered, signed.Entry); err != nil {
		return signed, &DetailError{Sentence: "The website has another app there than its list says, so it was refused.", Detail: err}
	}
	return signed, nil
}

func (c *change) download(ctx context.Context, entry component.Entry, archive string) error {
	total := uint64(entry.Size)
	c.report(Progress{App: c.ID, Step: StepDownload, Sentence: "Downloading.", Total: total})
	target := binaryfetch.Target{URL: entry.ArtifactURL, SHA256: entry.SHA256}
	stop := c.watchDownload(filepath.Dir(archive), total)
	defer stop()
	if err := binaryfetch.DownloadExact(ctx, target, archive, entry.Size); err != nil {
		return fmt.Errorf("the download did not arrive whole: %w", err)
	}
	return nil
}

// watchDownload reports how much has arrived, from the size of the file.
func (c *change) watchDownload(dir string, total uint64) func() {
	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				c.report(Progress{App: c.ID, Step: StepDownload, Sentence: "Downloading.", Done: min(sizeOf(dir), total), Total: total})
			}
		}
	}()
	return func() { close(done); <-finished }
}

func sizeOf(dir string) uint64 {
	entries, _ := os.ReadDir(dir)
	var size uint64
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			size += uint64(info.Size())
		}
	}
	return size
}

// trial starts next and makes it the current one only when it answers.
// Otherwise the one that was there runs again.
func (c *change) trial(ctx context.Context, next *placed) (Outcome, error) {
	wasRunning, err := c.runtime.Running(ctx, c.ID)
	if err != nil {
		return Outcome{}, err
	}
	try := appdata.Try{Release: next.ID, ReleasedAt: next.ReleasedAt, WasRunning: wasRunning, SameRelease: c.installed != nil && c.installed.ID == next.ID, Wanted: c.plan.Wish.DataCopy}
	if err := c.folder.data.WriteTry(try); err != nil {
		return Outcome{}, plain(err)
	}
	c.step("trying")
	if err := c.start(ctx, next, &try); err != nil {
		why := appdata.WhyTried
		if !try.Started || errors.As(err, new(*SilentError)) {
			why = appdata.WhySilent
		}
		return c.takeBack(ctx, why, err)
	}
	c.step("answered")
	c.say(StepSwitch, "It answers. Making it the one you use.")
	if err := c.folder.accept(ctx, try, c.step); err != nil {
		return c.takeBack(ctx, appdata.WhyTried, err)
	}
	c.step("switched")
	// It is the current one from here on. What follows only tidies.
	tidy := c.folder.data.EndTry()
	c.step("try forgotten")
	if c.Origin == "" && try.Before != "" {
		tidy = errors.Join(tidy, c.folder.data.Drop(try.Before))
	}
	if c.Origin != "" && !wasRunning {
		tidy = errors.Join(tidy, c.runtime.Stop(ctx, c.ID))
	}
	tidy = errors.Join(tidy, c.folder.sweep(ctx))
	if err := c.runtime.EnsureCommand(ctx, c.ID); err != nil {
		tidy = errors.Join(tidy, err)
	}
	outcome := Outcome{App: c.ID, Release: &next.Release, Sentence: fmt.Sprintf("%s %s is ready.", c.title(), next.Version)}
	if tidy != nil {
		outcome.Sentence += " Some leftovers will be tidied up later."
		outcome.Detail = tidy.Error()
	}
	return outcome, nil
}

func (c *change) start(ctx context.Context, next *placed, try *appdata.Try) error {
	if try.WasRunning {
		c.say(StepStop, "Stopping the one you have.")
	}
	// Also when none is known to run: one that was given up as failed may still
	// be alive and writing.
	if err := c.runtime.Stop(ctx, c.ID); err != nil {
		return err
	}
	c.step("old stopped")
	if c.Origin == repocontract.AppBundled {
		if err := c.folder.data.CarryOut(ctx, c.location.Path); err != nil {
			return err
		}
	}
	if err := c.checkRecoveryRoom(ctx); err != nil {
		return err
	}
	if err := c.prepareData(ctx, try); err != nil {
		return err
	}
	c.say(StepStart, "Starting the new one and waiting for it to answer.")
	// From here on somebody may use it, whatever happens to this program.
	try.Started = true
	if err := c.folder.data.WriteTry(*try); err != nil {
		return err
	}
	c.step("start on record")
	return c.runtime.Start(ctx, c.ID, next.path)
}

// prepareData keeps what is there, on record before anything can change it. When
// an older copy was asked for, that takes its place.
func (c *change) prepareData(ctx context.Context, try *appdata.Try) error {
	data, left := c.folder.data, appdata.Left{}
	if c.installed != nil {
		left.Release, left.ReleasedAt = c.installed.ID, c.installed.ReleasedAt
	}
	if try.Wanted != "" {
		c.say(StepData, "Putting the older copy of what you made in place, and keeping what you have now.")
		left.Why, left.KeptAt = appdata.WhyReplaced, data.NextCopy()
		try.Before = appdata.Copy{KeptAt: left.KeptAt}.ID()
		if err := data.WriteTry(*try); err != nil {
			return err
		}
		c.step("older data on record")
		if _, err := data.PutBack(ctx, try.Wanted, left); err != nil {
			return fmt.Errorf("the older copy of what you made could not be put back: %w", err)
		}
		c.step("older data put back")
		return nil
	}
	if !c.plan.Data.Kept {
		return nil // There is no room, and a person said yes to that.
	}
	c.say(StepData, "Copying what you made with it.")
	kept, err := data.Keep(ctx, left)
	if err != nil {
		return fmt.Errorf("what you made with it could not be copied: %w", err)
	}
	c.step("data copied")
	try.Before = kept.ID()
	if err := data.WriteTry(*try); err != nil {
		return err
	}
	c.step("copy on record")
	return nil
}

// accept makes a release that answered the current one. The one from before is
// marked when a person changed it.
func (f folder) accept(ctx context.Context, try appdata.Try, step func(string)) error {
	pointer, _, err := f.pointer()
	if err != nil {
		return err
	}
	previous := pointer.Previous
	if !try.SameRelease {
		previous = pointer.Current
	}
	if previous != "" && !try.SameRelease {
		release, err := f.release(previous)
		if err != nil {
			return err
		}
		changed, err := f.changedFiles(ctx, release)
		if err != nil {
			return err
		}
		if err := f.leave(previous, len(changed)); err != nil {
			return err
		}
		step("mine marked")
	}
	return f.writePointer(try.Release, previous)
}

// takeBack ends a try that failed. It finishes even when the caller gave up,
// because the app must not be left stopped. why is for what the release left.
func (c *change) takeBack(ctx context.Context, why appdata.Why, cause error) (Outcome, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), returnTimeout)
	defer cancel()
	c.say(StepReturn, "The new one did not work. Going back.")
	warning := ""
	if c.plan.Wish.WithoutCopy && c.plan.Data != nil && !c.plan.Data.Kept && c.plan.Data.Bytes > 0 {
		warning = " You continued without a copy, so changes to your data may remain."
	}
	if err := c.recoverApp(ctx, c.ID, why); err != nil {
		err = retryWhenClosed(err)
		sentence := "The new one did not work, and going back is not finished yet. "
		var refused appdata.Refusal
		if errors.As(err, &refused) {
			sentence += refused.Error() // It says what a person can do.
		} else {
			sentence += "Try again or start the app: Vrooli goes on where it stopped."
		}
		err = fmt.Errorf("the new one did not work (%w), and going back failed: %w", cause, err)
		if full := whenFull(err); full != err {
			return Outcome{}, &DetailError{Detail: err, Sentence: appdata.Refusal(full.Error() + warning)}
		}
		return Outcome{}, &DetailError{Detail: err, Sentence: appdata.Refusal(sentence + warning)}
	}
	outcome := Outcome{App: c.ID, Returned: true, Release: c.Installed, Detail: plain(cause).Error()}
	did := "start"
	if why == appdata.WhyTried {
		did = "work"
	}
	outcome.Sentence = fmt.Sprintf("%s did not %s on this computer, so it was not added.", c.title(), did)
	if c.Origin != "" {
		outcome.Sentence = fmt.Sprintf("The new version of %s did not %s on this computer, so you still have the one from before.", c.title(), did)
	}
	copies, err := c.folder.data.Copies()
	if err != nil {
		return outcome, err
	}
	if len(copies) > 0 && copies[0].Why == appdata.WhyTried && copies[0].Release == c.plan.To.ID {
		outcome.Sentence += " What was made with it meanwhile is kept until you delete it."
	}
	if errors.As(cause, new(*DetailError)) {
		outcome.Sentence += " " + cause.Error()
	}
	outcome.Sentence += warning
	return outcome, nil
}

// plain replaces the system's words where a person needs other ones.
func plain(err error) error {
	if errors.Is(err, syscall.ENOSPC) && !errors.As(err, new(*DetailError)) {
		return &DetailError{Sentence: "There is not enough room on the disk.", Detail: err}
	}
	return err
}

// Recover finishes what a stop in the middle left behind, for every app. An
// app that another program is changing right now is left alone.
func (a *Apps) Recover(ctx context.Context) error {
	if a.runtime == nil {
		return errNoRuntime
	}
	entries, err := os.ReadDir(a.appsRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range entries {
		if !item.IsDir() || !repocontract.IsScenarioSlug(item.Name()) {
			continue
		}
		// Never tidy a personal folder or another installer's transaction.
		dir := filepath.Join(a.appsRoot, item.Name())
		_, ownerErr := os.Lstat(filepath.Join(dir, appdata.DesktopOwnerFile))
		if ownerErr != nil && !errors.Is(ownerErr, os.ErrNotExist) {
			failures = append(failures, ownerErr)
			continue
		}
		if a.bundled != (ownerErr == nil) {
			continue
		}
		if !a.bundled && !hasInstallState(dir) {
			continue
		}
		unlock, err := a.dataOf(item.Name()).Lock(ctx)
		if errors.Is(err, ErrBusy) {
			continue
		}
		if err == nil {
			err = a.recoverApp(ctx, item.Name(), appdata.WhyCutOff)
			unlock()
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", item.Name(), err))
		}
	}
	return retryWhenClosed(whenFull(errors.Join(failures...)))
}

func hasInstallState(dir string) bool {
	for _, file := range []string{repocontract.AppPointerFile, appdata.TryFile, appdata.SwapFile} {
		if _, err := os.Lstat(filepath.Join(dir, file)); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	// An interruption after unpacking but before the first pointer can
	// leave a signed entry or an unfinished transfer.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), entrySuffix) || strings.HasPrefix(e.Name(), incomingPrefix) {
			return true
		}
	}
	return false
}

// recoverApp ends an unfinished change and deletes leftovers. The caller holds
// the app's lock, so a change that is on record has nobody left to finish it.
func (a *Apps) recoverApp(ctx context.Context, app string, why appdata.Why) error {
	f := a.folderOf(app)
	if a.bundled {
		if _, owned, err := f.data.Ownership(); err != nil || !owned {
			return err
		}
	}
	try, found, err := f.data.ReadTry()
	if err != nil {
		return err
	}
	if !found {
		return f.sweep(ctx)
	}
	pointer, _, err := f.pointer()
	if err != nil {
		return err
	}
	accepted := try.Accepted(pointer)
	if why == appdata.WhyCutOff && !try.Removing && !accepted && !try.Settled && try.Started && a.answers(ctx, f, try) {
		// It was used since, so finishing is right and going back is not.
		if err := f.accept(ctx, try, a.step); err == nil {
			return errors.Join(f.data.EndTry(), a.runtime.EnsureCommand(ctx, app), f.sweep(ctx))
		}
	}
	// Once the data is settled, whatever runs is the right one.
	if accepted == try.Removing && !try.Settled {
		if err := a.runtime.Stop(ctx, app); err != nil {
			return err
		}
		if err := f.data.Settle(ctx, why); err != nil {
			return err
		}
	}
	if try.WasRunning && !accepted {
		running, err := a.runtime.Running(ctx, app)
		if err != nil {
			return err
		}
		if !running {
			if err := a.startCurrent(ctx, app); err != nil {
				return fmt.Errorf("start the one from before: %w", err)
			}
		}
	}
	if try.Removing && accepted {
		return f.finishRemoval(ctx, try.Removal)
	}
	if err := f.data.EndTry(); err != nil {
		return err
	}
	return f.sweep(ctx)
}

// answers reports whether the release that was being tried still runs and
// answers.
func (a *Apps) answers(ctx context.Context, f folder, try appdata.Try) bool {
	running, err := a.runtime.Running(ctx, f.app)
	if err != nil || !running {
		return false
	}
	release, err := f.release(try.Release)
	// Starting what runs already only waits for its answer.
	return err == nil && a.runtime.Start(ctx, f.app, release.path) == nil
}

// finishRemoval deletes the files of an app whose pointer is gone. The copies of
// data that are a person's stay.
func (f folder) finishRemoval(ctx context.Context, review *appdata.Removal) error {
	var kept error
	clean := func(id string) error {
		if review != nil {
			if _, err := os.Lstat(f.path(id)); err == nil {
				current, err := f.reviewRelease(ctx, id)
				if err != nil {
					return err
				}
				if current != review.Releases[id] {
					kept = appdata.ErrRemovalChanged
					return f.leave(id, 1)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return f.dropRelease(id)
	}
	if err := errors.Join(f.eachRelease(clean), f.data.Prune(func(appdata.Copy) bool { return false })); err != nil {
		return err
	}
	if err := f.data.EndTry(); err != nil {
		return err
	}
	// Fails when something of the person's is there. That stays.
	_ = os.Remove(f.dir)
	return kept
}

// remove takes an added app away. The pointer is what decides: until it is gone
// nothing is lost, and from then on a stop only means that the rest is done
// later.
func (c *change) remove(ctx context.Context) (Outcome, error) {
	running, err := c.runtime.Running(ctx, c.ID)
	if err != nil {
		return Outcome{}, err
	}
	wish := c.plan.Wish
	try := appdata.Try{Removing: true, Release: c.installed.ID, ReleasedAt: c.installed.ReleasedAt, WasRunning: running, DeleteData: wish.DeleteData, Wanted: wish.DataCopy, Removal: c.plan.removal}
	if err := c.folder.data.WriteTry(try); err != nil {
		return Outcome{}, plain(err)
	}
	c.step("removal on record")
	c.say(StepStop, "Stopping it.")
	if err := c.runtime.Stop(ctx, c.ID); err != nil {
		return Outcome{}, errors.Join(err, c.folder.data.EndTry())
	}
	c.step("stopped to remove")
	if err := c.checkRecoveryRoom(ctx); err != nil {
		return Outcome{}, errors.Join(err, c.recoverApp(ctx, c.ID, appdata.WhyCutOff))
	}
	// A final save may have happened while the app was stopping. Until
	// the pointer goes, stale approval can still be taken back in full.
	if current, err := c.reviewRemoval(ctx, wish); err != nil || !try.Removal.Same(current) {
		return Outcome{}, errors.Join(ErrPlanChanged, err, c.recoverApp(ctx, c.ID, appdata.WhyCutOff))
	}
	c.say(StepRemove, "Removing its files.")
	if err := removeFile(c.folder.path(repocontract.AppPointerFile)); err != nil {
		return Outcome{}, err
	}
	c.step("pointer removed")
	if err := c.folder.data.Settle(ctx, appdata.WhyCutOff); err != nil {
		return Outcome{}, fmt.Errorf("the app is removed, but what you made with it is not as you asked yet: %w", err)
	}
	c.step("data settled")
	if err := c.folder.finishRemoval(ctx, try.Removal); err != nil {
		return Outcome{}, err
	}
	c.step("files removed")
	outcome := Outcome{App: c.ID, Sentence: c.title() + " is removed. What you made with it is still here."}
	switch {
	case wish.DeleteData:
		outcome.Sentence = c.title() + " and everything you made with it are removed."
	case wish.DataCopy != "":
		outcome.Sentence = c.title() + " is removed. The older copy of what you made with it is in use, and what you had is kept as a copy."
	}
	switch {
	case c.location.Shadowed == "":
		if command := c.command(); command != "" {
			if err := c.runtime.RemoveCommand(ctx, command); err != nil {
				outcome.Sentence += " Its terminal command could not be removed."
				outcome.Detail = err.Error()
			}
		}
	case running:
		if err := c.startCurrent(ctx, c.ID); err != nil {
			outcome.Sentence += " The one that came with Vrooli did not start."
			outcome.Detail = err.Error()
		}
	}
	return outcome, nil
}

// removeAside deletes one copy that a person changed. The app keeps running.
func (c *change) removeAside(ctx context.Context) (Outcome, error) {
	id := c.plan.Wish.Release
	c.say(StepRemove, "Deleting the copy you changed.")
	if c.previous != nil && c.previous.ID == id {
		if err := c.folder.writePointer(c.installed.ID, ""); err != nil {
			return Outcome{}, err
		}
	}
	if err := errors.Join(c.folder.dropRelease(id), c.folder.sweep(ctx)); err != nil {
		return Outcome{}, err
	}
	return Outcome{App: c.ID, Release: c.Installed, Sentence: "The copy of " + c.title() + " that you changed is deleted."}, nil
}

// removeDataCopy deletes one kept copy of what was made with the app, for the
// person who asked for exactly that.
func (c *change) removeDataCopy(ctx context.Context) (Outcome, error) {
	c.say(StepRemove, "Deleting that copy.")
	if err := errors.Join(c.folder.data.Drop(c.plan.Wish.DeleteCopy), c.folder.sweep(ctx)); err != nil {
		return Outcome{}, err
	}
	return Outcome{App: c.ID, Release: c.Installed, Sentence: "That copy of what you made with " + c.title() + " is deleted. What you use now stays as it is."}, nil
}

// command is the terminal command that the added release brought, if any.
func (c *change) command() string {
	var manifest struct {
		CLI struct {
			Enabled bool   `json:"enabled"`
			Command string `json:"command"`
		} `json:"cli"`
	}
	if json.Unmarshal(c.installed.entry.Manifest, &manifest) != nil || !manifest.CLI.Enabled {
		return ""
	}
	return manifest.CLI.Command
}
