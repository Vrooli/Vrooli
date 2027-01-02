package appinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appdata"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const app = "alpha"

// fakeRuntime is a computer that runs one app at a time. What runs is in a
// file, so that it outlives the program that started it, as a real app does.
type fakeRuntime struct {
	state   string
	root    string
	home    string
	refusal string
	// lacks is what this computer does not have, by name, until a file with that
	// name is in the folder brought.
	lacks         map[string]Need
	brought       string
	offline, full bool
	// filler is what a release that fills the disk fills it with.
	filler string
}

// Running is false for an app that was given up as failed, also when it still
// lives. See c.givenUp.
func (r fakeRuntime) Running(context.Context, string) (bool, error) {
	_, err := os.Stat(r.state)
	_, failed := os.Stat(r.state + ".failed")
	return err == nil && failed != nil, nil
}

func (r fakeRuntime) Start(_ context.Context, id, path string) error {
	if path == "" {
		location, err := repocontract.LocateApp(r.root, r.home, id)
		if err != nil {
			return err
		}
		path = location.Path
	}
	if err := os.WriteFile(r.state, []byte(path), 0o600); err != nil {
		return err
	}
	// A release with a database brings what is there to its own form, and
	// cannot read a later one.
	if mine, err := os.ReadFile(filepath.Join(path, "db")); err == nil {
		there, err := os.ReadFile(filepath.Join(dataIn(r.home), "db"))
		if err == nil && string(there) > string(mine) {
			return &SilentError{fmt.Errorf("it cannot read a database of form %s", there)}
		}
		if err := errors.Join(os.MkdirAll(dataIn(r.home), 0o700), os.WriteFile(filepath.Join(dataIn(r.home), "db"), mine, 0o600)); err != nil {
			return err
		}
	}
	// One that is slow answers when it is asked a second time.
	if _, err := os.Stat(filepath.Join(path, "slow")); err == nil && !there(path+".asked") {
		return errors.Join(errors.New("no answer yet"), os.WriteFile(path+".asked", nil, 0o600))
	}
	// One that runs as another user leaves things that this one may not open.
	for name, dir := range map[string]string{"closes": filepath.Join(dataIn(r.home), "zz"), "takes": dataIn(r.home)} {
		if !there(filepath.Join(path, name)) {
			continue
		}
		if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "inside"), []byte("still here"), 0o600), os.Chmod(dir, 0o500), os.Chmod(filepath.Join(dir, "inside"), 0)); err != nil {
			return err
		}
	}
	if there(filepath.Join(path, "fills")) {
		return r.fill()
	}
	// One that serves takes a request before it fails.
	if there(filepath.Join(path, "serves")) {
		return errors.Join(errors.New("it stopped answering"), os.WriteFile(filepath.Join(dataIn(r.home), "notes"), []byte("typed into it"), 0o600))
	}
	if there(filepath.Join(path, "broken")) {
		return &SilentError{errors.New("it did not answer")}
	}
	return nil
}

// Stop also notes whether the change was on record by then.
func (r fakeRuntime) Stop(_ context.Context, id string) error {
	for _, path := range []string{r.state, r.state + ".failed"} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	_, err := os.Stat(filepath.Join(r.home, ".vrooli", "apps", id, appdata.TryFile))
	err = os.WriteFile(r.state+".stopped", []byte(strconv.FormatBool(err == nil)), 0o600)
	if r.filler != "" && there(r.filler) {
		_ = r.fill() // Other programs take what this one leaves.
	}
	return err
}

func (r fakeRuntime) EnsureCommand(context.Context, string) error { return nil }
func (r fakeRuntime) RemoveCommand(context.Context, string) error { return nil }

func (r fakeRuntime) Missing(_ context.Context, manifest []byte) ([]Need, error) {
	var app struct {
		HostTools []struct{ Name string }
	}
	err := json.Unmarshal(manifest, &app)
	var needs []Need
	for _, tool := range app.HostTools {
		if need, lacks := r.lacks[tool.Name]; lacks && !there(filepath.Join(r.brought, tool.Name)) {
			needs = append(needs, need)
		}
	}
	return needs, err
}

// Provide also notes whether an app ran meanwhile.
func (r fakeRuntime) Provide(_ context.Context, _ []byte, needs []Need) error {
	if r.offline {
		return errors.New("lookup nodejs.org: no such host")
	}
	if r.full {
		return &os.PathError{Op: "write", Path: "/home/x/.vrooli/opt", Err: syscall.ENOSPC}
	}
	var err error
	for _, need := range needs {
		if need.Brought {
			err = errors.Join(err, os.WriteFile(filepath.Join(r.brought, strings.ToLower(need.Name)), []byte(strconv.FormatBool(there(r.state))), 0o600))
		}
	}
	return err
}

// fill takes all the room there is, also what was freed since the last time.
func (r fakeRuntime) fill() error {
	file, err := os.OpenFile(r.filler, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	// A broken fixture must never fill the host filesystem.
	for i := 0; err == nil && i < (20<<20)/4096; i++ {
		_, err = file.Write(make([]byte, 4096))
	}
	if err == nil {
		err = errors.New("the test disk was larger than expected")
	}
	return errors.Join(err, file.Close())
}

func (r fakeRuntime) Refusal(context.Context, string) (string, error) {
	return r.refusal, nil
}

func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func dataIn(home string) string { return filepath.Join(home, ".vrooli", "data", "vrooli", app) }

type computer struct {
	t       *testing.T
	room    int64
	root    string
	home    string
	site    *releasetest.Site
	runtime fakeRuntime
}

func newComputer(t *testing.T) *computer {
	t.Helper()
	root, home := t.TempDir(), t.TempDir()
	testkitgo.WriteRepoContract(t, root, "scenarios")
	return &computer{t: t, room: 1 << 40, root: root, home: home, site: releasetest.NewSite(t, releasetest.NewKey(t)),
		runtime: fakeRuntime{state: filepath.Join(t.TempDir(), "running"), root: root, home: home}}
}

func (c *computer) apps() *Apps {
	c.t.Helper()
	apps, err := Open(Options{Root: c.root, Home: c.home, Runtime: c.runtime, Key: c.site.Key.PublicPEM, Site: c.site.URL, OS: "linux", Arch: "amd64"})
	if err != nil {
		c.t.Fatal(err)
	}
	apps.free = func(string) (int64, error) { return c.room, nil }
	return apps
}

func (c *computer) data(name string) string {
	c.t.Helper()
	return read(c.t, filepath.Join(dataIn(c.home), name))
}

func (c *computer) copies() []appdata.Copy {
	c.t.Helper()
	copies, err := c.apps().dataOf(app).Copies()
	if err != nil {
		c.t.Fatal(err)
	}
	return copies
}

func (c *computer) appDir() string { return filepath.Join(c.home, ".vrooli", "apps", app) }

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func appFiles(says string) map[string]string {
	return map[string]string{
		".vrooli/service.json": `{"service":{"name":"` + app + `"},"components":{"api":{}}}`,
		"says":                 says,
	}
}

// offer publishes a release. Every release has the same version number, as most
// real ones do.
func (c *computer) offer(day int, says string, extra ...string) component.Entry {
	c.t.Helper()
	return c.offerFrom(component.VrooliPublisher, day, says, extra...)
}

func (c *computer) offerFrom(publisher string, day int, says string, extra ...string) component.Entry {
	c.t.Helper()
	tree := filepath.Join(c.t.TempDir(), "tree")
	files := appFiles(says)
	var tools []string
	for _, name := range extra {
		if strings.HasSuffix(name, "/") {
			must(c.t, os.MkdirAll(filepath.Join(tree, name), 0o755))
			continue
		}
		if tool, needs := strings.CutPrefix(name, "needs "); needs {
			tools = append(tools, fmt.Sprintf(`{"name":%q}`, tool))
			continue
		}
		files[name] = "x"
		if name == "db" {
			files[name] = strconv.Itoa(day)
		}
	}
	if len(tools) > 0 {
		files[".vrooli/service.json"] = `{"service":{"name":"` + app + `"},"components":{"api":{}},"hostTools":[` + strings.Join(tools, ",") + `]}`
	}
	writeFiles(c.t, tree, files)
	signed := c.site.Offer(tree, component.Entry{Version: "1.0.0", Publisher: publisher, OS: "linux", Arch: "amd64",
		ReleasedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)})
	if _, err := c.apps().Refresh(context.Background()); err != nil {
		c.t.Fatal(err)
	}
	return signed.Entry
}

func (c *computer) plan(wish Wish) Plan {
	c.t.Helper()
	plan, err := c.apps().Plan(context.Background(), wish)
	if err != nil {
		c.t.Fatal(err)
	}
	return plan
}

func (c *computer) try(action Action) (Outcome, error) {
	c.t.Helper()
	return c.ask(Wish{Action: action})
}

func (c *computer) ask(wish Wish) (Outcome, error) {
	c.t.Helper()
	wish.App = app
	plan := c.plan(wish)
	return c.apps().Apply(context.Background(), plan.Wish, plan.Digest, nil)
}

func (c *computer) do(action Action) Outcome {
	c.t.Helper()
	outcome, err := c.try(action)
	if err != nil {
		c.t.Fatalf("%s: %v", action, err)
	}
	return outcome
}

func (c *computer) grant(wish Wish) Outcome {
	c.t.Helper()
	outcome, err := c.ask(wish)
	if err != nil {
		c.t.Fatalf("%+v: %v", wish, err)
	}
	return outcome
}

func (c *computer) look() App {
	c.t.Helper()
	library, err := c.apps().Library(context.Background())
	if err != nil {
		c.t.Fatal(err)
	}
	if len(library.Unreadable) != 0 {
		c.t.Fatalf("unreadable: %v", library.Unreadable)
	}
	for _, item := range library.Apps {
		if item.ID == app {
			return item
		}
	}
	return App{}
}

// says is what the copy that would start now says.
func (c *computer) says() string {
	c.t.Helper()
	location, err := repocontract.LocateApp(c.root, c.home, app)
	if err != nil {
		return ""
	}
	return read(c.t, filepath.Join(location.Path, "says"))
}

// running is what the copy that runs says, or empty when none does.
func (c *computer) running() string {
	c.t.Helper()
	path, err := os.ReadFile(c.runtime.state)
	if err != nil {
		return ""
	}
	return read(c.t, filepath.Join(string(path), "says"))
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// leftovers are the files that nothing accounts for.
func (c *computer) leftovers() []string {
	c.t.Helper()
	left, err := os.ReadDir(filepath.Dir(dataIn(c.home)))
	for _, entry := range left {
		if err == nil && entry.Name() != app {
			return []string{entry.Name()}
		}
	}
	entries, err := os.ReadDir(c.appDir())
	if err != nil {
		return nil
	}
	pointer, _ := repocontract.ReadAppPointer(c.appDir(), app)
	used := map[string]bool{"": pointer.Previous == "", pointer.Current: true, pointer.Previous: true}
	accounted := map[string]bool{}
	for _, item := range entries {
		if id, found := strings.CutSuffix(item.Name(), asideSuffix); found {
			used[id] = true
			for _, suffix := range []string{"", asideSuffix, entrySuffix, filesSuffix, checkedSuffix} {
				accounted[id+suffix] = true
			}
		}
	}
	for _, kept := range c.copies() {
		if kept.Mine() {
			accounted[kept.ID()], accounted[kept.ID()+appdata.CopySuffix] = true, true
			continue
		}
		if used[kept.Release] {
			used[kept.Release] = false // One for each release.
			accounted[kept.ID()], accounted[kept.ID()+appdata.CopySuffix] = true, true
		}
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if accounted[name] {
			continue
		}
		if name != repocontract.AppPointerFile && !strings.HasPrefix(name, pointer.Current) && (pointer.Previous == "" || !strings.HasPrefix(name, pointer.Previous)) {
			names = append(names, name)
		}
	}
	if pointer.Current == "" && len(entries) > 2*len(c.mine()) {
		names = append(names, "folder without an app")
	}
	return names
}

func TestAddUpdateGoBackRemove(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	if got := c.look(); got.Origin != "" || got.Offered == nil || got.Name != "The alpha" || got.Price != PriceIncluded {
		t.Fatalf("on offer: %+v", got)
	}
	if outcome := c.do(ActionAdd); outcome.Release == nil || c.running() != "one" {
		t.Fatalf("add: %+v, running %q", outcome, c.running())
	}
	if got := c.look(); got.Origin != repocontract.AppAdded || got.Update != UpdateCurrent || got.Previous != nil {
		t.Fatalf("added: %+v", got)
	}

	c.offer(2, "two")
	if got := c.look(); got.Update != UpdateAvailable {
		t.Fatalf("same version number, later release: %+v", got)
	}
	c.do(ActionUpdate)
	if c.says() != "two" || c.running() != "two" {
		t.Fatalf("after update: says %q, running %q", c.says(), c.running())
	}

	c.do(ActionGoBack)
	if got := c.look(); c.running() != "one" || got.Update != UpdateAvailable || got.Previous == nil {
		t.Fatalf("after going back: running %q, %+v", c.running(), got)
	}

	c.offer(3, "three")
	c.do(ActionUpdate)
	c.do(ActionRemove)
	if got := c.look(); c.running() != "" || got.Origin != "" {
		t.Fatalf("after remove: running %q, %+v", c.running(), got)
	}
	if _, err := os.Stat(c.appDir()); !os.IsNotExist(err) {
		t.Fatalf("the app's folder is still there: %v", c.leftovers())
	}
}

func TestOnlyTwoReleasesAreKept(t *testing.T) {
	c := newComputer(t)
	for day := 1; day <= 4; day++ {
		c.offer(day, strconv.Itoa(day))
		if day == 1 {
			c.do(ActionAdd)
		} else {
			c.do(ActionUpdate)
		}
	}
	if left := c.leftovers(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if got := c.look(); got.Previous == nil || got.Previous.ReleasedAt.Day() != 3 {
		t.Fatalf("previous = %+v", got.Previous)
	}
}

func TestAnUpdateThatDoesNotAnswerGoesBackByItself(t *testing.T) {
	for _, running := range []bool{true, false} {
		t.Run(fmt.Sprintf("running %v", running), func(t *testing.T) {
			c := newComputer(t)
			c.offer(1, "one")
			c.do(ActionAdd)
			want := "one"
			if !running {
				want = ""
				if err := c.runtime.Stop(context.Background(), app); err != nil {
					t.Fatal(err)
				}
			}
			c.offer(2, "two", "broken")
			outcome := c.do(ActionUpdate)
			if !outcome.Returned || !strings.Contains(outcome.Detail, "it did not answer") || strings.Contains(outcome.Sentence, "it did not answer") {
				t.Fatalf("outcome = %+v", outcome)
			}
			if c.says() != "one" || c.running() != want || len(c.leftovers()) != 0 {
				t.Fatalf("says %q, running %q, left %v", c.says(), c.running(), c.leftovers())
			}
		})
	}
}

func TestAnAddThatDoesNotAnswerLeavesNothing(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "broken")
	if outcome := c.do(ActionAdd); !outcome.Returned || outcome.Release != nil {
		t.Fatalf("outcome = %+v", outcome)
	}
	if c.look().Origin != "" || c.running() != "" || len(c.leftovers()) != 0 {
		t.Fatalf("left behind: %v", c.leftovers())
	}
}

func TestAnAppThatSleptSleepsAfterItsUpdate(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	if err := c.runtime.Stop(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	c.offer(2, "two")
	c.do(ActionUpdate)
	if c.says() != "two" || c.running() != "" {
		t.Fatalf("says %q, running %q", c.says(), c.running())
	}
}

func TestWhatIsNeverReplaced(t *testing.T) {
	for _, test := range []struct {
		name    string
		arrange func(c *computer)
		action  Action
		state   UpdateState
		blocked string
	}{
		{"changed here", func(c *computer) {
			writeFiles(c.t, c.look().path(c), map[string]string{"says": "mine"})
			c.offer(2, "two")
		}, ActionUpdate, UpdateChangedHere, "You changed this one"},
		{"another publisher", func(c *computer) { c.offerFrom("Somebody else", 2, "two") }, ActionUpdate, UpdateOtherPublisher, "Yours is from Vrooli and the one on offer is from Somebody else"},
		{"withdrawn", func(c *computer) {
			c.site.Change(func(list *listv1.AppList) {
				list.Apps = nil
				list.Withdrawn = []*listv1.WithdrawnApp{{Id: app, WithdrawnAt: timestamppb.Now(), Reason: "It has a fault."}}
			})
			if _, err := c.apps().Refresh(context.Background()); err != nil {
				c.t.Fatal(err)
			}
		}, ActionUpdate, UpdateWithdrawn, "It keeps working"},
		{"older on offer", func(c *computer) {
			c.site.Change(func(list *listv1.AppList) {
				list.Apps[0].Packages[0].ReleasedAt = timestamppb.New(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
				list.Apps[0].Packages[0].Sha256 = strings.Repeat("a", 64)
			})
			if _, err := c.apps().Refresh(context.Background()); err != nil {
				c.t.Fatal(err)
			}
		}, ActionUpdate, UpdateCurrent, "newest"},
		{"already here", func(*computer) {}, ActionAdd, UpdateCurrent, "already on this computer"},
		{"put away", func(c *computer) {
			c.offer(2, "two")
			c.runtime.refusal = "It is put away. Bring it back first."
		}, ActionUpdate, UpdateAvailable, "put away"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := newComputer(t)
			c.offer(1, "one")
			c.do(ActionAdd)
			test.arrange(c)
			if got := c.look().Update; got != test.state {
				t.Errorf("state = %q, want %q", got, test.state)
			}
			before := c.says()
			plan := c.plan(Wish{Action: test.action, App: app})
			if !strings.Contains(plan.Blocked, test.blocked) || plan.To != nil {
				t.Errorf("plan = %+v", plan)
			}
			if _, err := c.apps().Apply(context.Background(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrBlocked) {
				t.Errorf("apply = %v", err)
			}
			if c.says() != before || c.running() != before {
				t.Errorf("it was replaced: says %q", c.says())
			}
		})
	}
}

// path is where the installed release is.
func (a App) path(c *computer) string { return filepath.Join(c.appDir(), a.Installed.ID) }

func TestChangedFilesAreNamedUntilTheyAreAsBefore(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "sub/kept", "sub/deleted")
	c.do(ActionAdd)
	here := c.look().path(c)
	changed := func(want ...string) {
		t.Helper()
		// Repeated reviews must agree without relying on a stat cache.
		for range 2 {
			if got := c.look(); !slices.Equal(got.ChangedFiles, want) || got.ChangedFileCount != len(want) {
				t.Fatalf("changed = %d %v, want %v", got.ChangedFileCount, got.ChangedFiles, want)
			}
		}
	}
	changed()
	writeFiles(t, here, map[string]string{"says": "eno", "added/new": "x"})
	if err := os.Remove(filepath.Join(here, "sub", "deleted")); err != nil {
		t.Fatal(err)
	}
	changed("added/new", "says", "sub/deleted")
	writeFiles(t, here, map[string]string{"says": "one", "sub/deleted": "x"})
	changed("added/new")
	if err := os.Remove(filepath.Join(here, "added", "new")); err != nil {
		t.Fatal(err)
	}
	changed("added/")
	if err := os.Remove(filepath.Join(here, "added")); err != nil {
		t.Fatal(err)
	}
	changed()
	if err := os.Remove(filepath.Join(here, "sub", "kept")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(here, "sub", "deleted"), filepath.Join(here, "sub", "kept")); err != nil {
		t.Skip("this system makes no links")
	}
	changed("sub/kept")
}

func TestManyChangedFilesAreCountedButNotAllNamed(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	files := map[string]string{}
	for i := range maxChangedNames + 5 {
		files[fmt.Sprintf("new-%03d", i)] = "x"
	}
	writeFiles(t, c.look().path(c), files)
	if got := c.look(); got.ChangedFileCount != maxChangedNames+5 || len(got.ChangedFiles) != maxChangedNames {
		t.Fatalf("counted %d, named %d", got.ChangedFileCount, len(got.ChangedFiles))
	}
}

func TestAChangedListOfFilesHidesNothing(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	installed := c.look()
	writeFiles(t, installed.path(c), map[string]string{"says": "mine"})
	f := c.apps().folderOf(app)
	if err := f.writeFiles(t.Context(), installed.Installed.ID, installed.path(c)); err != nil {
		t.Fatal(err)
	}
	library, err := c.apps().Library(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if reason := library.Unreadable[app]; !strings.Contains(reason, "not the signed one") {
		t.Fatalf("unreadable = %q", reason)
	}
}

func TestAPlanThatNoLongerFitsIsRefused(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.offer(2, "two")
	plan := c.plan(Wish{Action: ActionUpdate, App: app})
	c.offer(3, "three")
	if _, err := c.apps().Apply(context.Background(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("err = %v", err)
	}
	if c.says() != "one" {
		t.Fatalf("says %q", c.says())
	}
}

func TestADownloadThatIsNotTheSignedOneIsRefused(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	entry := c.offer(2, "two")
	for name, content := range map[string][]byte{
		"too large":  make([]byte, entry.Size+1),
		"too small":  make([]byte, entry.Size-1),
		"other file": make([]byte, entry.Size),
	} {
		t.Run(name, func(t *testing.T) {
			c.site.ReplaceArchive(entry, content)
			if _, err := c.try(ActionUpdate); err == nil {
				t.Fatal("accepted")
			}
			if c.says() != "one" || c.running() != "one" || len(c.leftovers()) != 0 {
				t.Fatalf("says %q, running %q, left %v", c.says(), c.running(), c.leftovers())
			}
		})
	}
}

func TestAPackageSignedWithAnotherKeyIsRefused(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	entry := c.offer(2, "two")
	c.site.ReplaceEntry(releasetest.NewKey(t).Entry(t, entry))
	if _, err := c.try(ActionUpdate); err == nil || !strings.Contains(err.Error(), "right key") {
		t.Fatalf("err = %v", err)
	}
	if c.says() != "one" {
		t.Fatalf("says %q", c.says())
	}
}

// A later Vrooli takes apps straight from another computer. A person who goes
// back to this one keeps the app, and hears why nothing else can be done to it.
func TestAnAppFromAnotherComputerIsNamedAndNotTakenForASignedOne(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	path := c.apps().folderOf(app).path(c.look().Installed.ID + entrySuffix)
	var entry component.SignedEntry
	must(t, readJSON(path, &entry))
	entry.Signature.Algorithm, entry.Signature.KeyID, entry.Signature.Signature = "handed-over", "the-computer-upstairs", ""
	must(t, writeJSON(path, entry))

	library, err := c.apps().Library(t.Context())
	if err != nil || !strings.Contains(library.Unreadable[app], "came from another computer") || !strings.Contains(library.Unreadable[app], "keeps working") {
		t.Fatalf("library %+v, %v", library, err)
	}
	for _, action := range []Action{ActionUpdate, ActionRemove} {
		if _, err := c.apps().Plan(t.Context(), Wish{Action: action, App: app}); err == nil || !strings.Contains(err.Error(), "came from another computer") {
			t.Fatalf("%s: %v", action, err)
		}
	}
	if _, err := c.apps().Refresh(t.Context()); err != nil {
		t.Fatalf("it stops the list of all apps: %v", err)
	}
	if c.says() != "one" || c.running() != "one" {
		t.Fatalf("says %q, running %q", c.says(), c.running())
	}
}

func TestTheSiteCannotSayThatAnAppCameFromAnotherComputer(t *testing.T) {
	c := newComputer(t)
	entry := releasetest.NewKey(t).Entry(t, c.offer(1, "one"))
	entry.Signature.Algorithm, entry.Signature.KeyID, entry.Signature.Signature = "handed-over", "the-computer-upstairs", ""
	c.site.ReplaceEntry(entry)
	if _, err := c.try(ActionAdd); err == nil || !strings.Contains(err.Error(), "right key") || c.look().Origin != "" || len(c.leftovers()) != 0 {
		t.Fatalf("err = %v, left %v", err, c.leftovers())
	}
}

func TestRemoveKeepsDataUnlessAsked(t *testing.T) {
	for _, deleteData := range []bool{false, true} {
		t.Run(fmt.Sprintf("delete %v", deleteData), func(t *testing.T) {
			c := newComputer(t)
			c.offer(1, "one")
			c.do(ActionAdd)
			data := dataIn(c.home)
			writeFiles(t, data, map[string]string{"notes": "mine"})
			plan := c.plan(Wish{Action: ActionRemove, App: app, DeleteData: deleteData})
			if _, err := c.apps().Apply(context.Background(), plan.Wish, plan.Digest, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(data, "notes")); os.IsNotExist(err) != deleteData {
				t.Fatalf("data: %v", err)
			}
		})
	}
}

func TestAnOwnAppIsNeverTouched(t *testing.T) {
	c := newComputer(t)
	writeFiles(t, c.appDir(), appFiles("mine"))
	c.offer(1, "one")
	if got := c.look(); got.Origin != repocontract.AppOwn || got.Offered != nil || got.Publisher != "" {
		t.Fatalf("own app = %+v", got)
	}
	for _, action := range []Action{ActionAdd, ActionUpdate, ActionGoBack, ActionRemove} {
		if _, err := c.try(action); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s = %v", action, err)
		}
	}
	if err := c.apps().Recover(context.Background()); err != nil || c.says() != "mine" {
		t.Fatalf("says %q, %v", c.says(), err)
	}
}

// bundle puts a copy in Vrooli's own files, as a release from day 1 with data.
func (c *computer) bundle(says string) string {
	c.t.Helper()
	dir := filepath.Join(c.root, "scenarios", app)
	writeFiles(c.t, dir, appFiles(says))
	writeFiles(c.t, dataIn(c.home), map[string]string{"notes": "years of work"})
	receipt, err := json.Marshal(map[string]any{"schema_version": 1, "version": "1.0.0", "source_root": c.root, "built_at": "2026-12-01T00:00:00Z"})
	if err != nil {
		c.t.Fatal(err)
	}
	writeFiles(c.t, filepath.Join(c.home, ".vrooli"), map[string]string{"release-receipt.json": string(receipt)})
	return dir
}

func TestABundledAppIsUpdatedByAPackageInFrontOfIt(t *testing.T) {
	c := newComputer(t)
	c.bundle("bundled")
	if err := c.runtime.Start(context.Background(), app, ""); err != nil {
		t.Fatal(err)
	}
	c.offer(2, "two")
	c.do(ActionUpdate)
	if c.running() != "two" || c.data("notes") != "years of work" {
		t.Fatalf("running %q", c.running())
	}
	writeFiles(t, dataIn(c.home), map[string]string{"notes": "and one more day"})
	c.do(ActionRemove)
	if c.running() != "bundled" || c.data("notes") != "and one more day" {
		t.Fatalf("after remove: running %q", c.running())
	}
}

func TestTheAppThatCameWithVrooliCanGetItsDataBack(t *testing.T) {
	c := newComputer(t)
	writeFiles(t, c.bundle("bundled"), map[string]string{"db": "1"})
	if err := c.runtime.Start(t.Context(), app, ""); err != nil {
		t.Fatal(err)
	}
	c.offer(2, "two", "db")
	c.do(ActionUpdate)
	writeFiles(t, dataIn(c.home), map[string]string{"notes": "and one more day"})
	plan := c.plan(Wish{Action: ActionRemove, App: app})
	if len(plan.Data.Copies) != 1 || !strings.Contains(strings.Join(plan.Sentences, " "), "It may not be able to read") {
		t.Fatalf("plan = %+v", plan)
	}
	wish := Wish{Action: ActionRemove, DataCopy: plan.Data.Copies[0].ID}
	c.grant(wish)
	if c.running() != "bundled" || c.data("db") != "1" || c.data("notes") != "years of work" || len(c.leftovers()) != 0 {
		t.Fatalf("running %q, left %v", c.running(), c.leftovers())
	}
	if !c.keeps("and one more day") {
		t.Fatal("what was made with the newer one is gone")
	}
}

func TestSourceThatIsBeingWorkedOnIsNotOfferedAnUpdate(t *testing.T) {
	c := newComputer(t)
	writeFiles(t, filepath.Join(c.root, "scenarios", app), appFiles("source"))
	c.offer(2, "two")
	if got := c.look(); got.Update != UpdateNone {
		t.Fatalf("update = %q", got.Update)
	}
}

// The next two tests stop the program for real: a second process does the work
// and leaves without any clean-up at the step it is told.

const killEnv = "APPINSTALL_TEST_KILL"

type killOrder struct {
	Root, Home, Site, State string
	Key                     []byte
	Wish                    Wish
	At                      int
}

func TestKilledChild(t *testing.T) {
	encoded := os.Getenv(killEnv)
	if encoded == "" {
		t.Skip("only runs as the child of TestKilledAtEveryStep")
	}
	var order killOrder
	if err := json.Unmarshal([]byte(encoded), &order); err != nil {
		t.Fatal(err)
	}
	apps, err := Open(Options{Root: order.Root, Home: order.Home, Key: order.Key, Site: order.Site, OS: "linux", Arch: "amd64",
		Runtime: fakeRuntime{state: order.State, root: order.Root, home: order.Home}})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	apps.step = func(name string) {
		if n++; n == order.At {
			fmt.Println("killed at: " + name)
			os.Exit(137)
		}
	}
	plan, err := apps.Plan(context.Background(), order.Wish)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apps.Apply(context.Background(), plan.Wish, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
}

func (c *computer) killAt(wish Wish, at int) (step string, killed bool) {
	c.t.Helper()
	order, err := json.Marshal(killOrder{Root: c.root, Home: c.home, Site: c.site.URL, State: c.runtime.state, Key: c.site.Key.PublicPEM, Wish: wish, At: at})
	if err != nil {
		c.t.Fatal(err)
	}
	command := exec.Command(os.Args[0], "-test.run=^TestKilledChild$", "-test.v")
	command.Env = append(os.Environ(), killEnv+"="+string(order))
	output, err := command.CombinedOutput()
	if _, after, found := strings.Cut(string(output), "killed at: "); found {
		return strings.TrimSpace(after), true
	}
	if err != nil {
		c.t.Fatalf("child: %v\n%s", err, output)
	}
	return "", false
}

func TestKilledAtEveryStep(t *testing.T) {
	one := func(c *computer) { c.offer(1, "one", "db"); c.do(ActionAdd); c.note("first") }
	two := func(c *computer) { one(c); c.offer(2, "two", "db") }
	both := func(c *computer) { two(c); c.do(ActionUpdate); c.note("second") }
	mine := func(c *computer) { two(c); writeFiles(c.t, c.look().path(c), map[string]string{"extra": "mine"}) }
	bundled := func(c *computer) {
		writeFiles(c.t, c.bundle("bundled"), map[string]string{"db": "1"})
		if err := c.runtime.Start(context.Background(), app, ""); err != nil {
			c.t.Fatal(err)
		}
		c.note("first")
		c.offer(2, "two", "db")
	}
	// The new one answered, and nobody wrote down yet that it is the one in use.
	inDoubt := []string{"answered", "mine marked"}
	switched, removed := []string{"switched", "try forgotten"}, []string{"pointer removed", "data settled", "files removed"}
	for _, test := range []struct {
		name    string
		arrange func(c *computer)
		wish    func(c *computer) Wish
		// before and after are what may run, and the note that goes with it:
		// the old one until the switch, the new one from the switch on.
		before, after         string
		noteBefore, noteAfter string
		switched              []string
	}{
		{"add", func(c *computer) { c.offer(1, "one", "db") }, ask(Wish{Action: ActionAdd}), "", "one", "", "", switched},
		{"update", two, ask(Wish{Action: ActionUpdate}), "one", "two", "first", "first", switched},
		{"update of a bundled one", bundled, ask(Wish{Action: ActionUpdate}), "bundled", "two", "first", "first", switched},
		{"update of a changed one", mine, ask(Wish{Action: ActionUpdate, SetMineAside: true}), "one", "two", "first", "first", switched},
		{"go back with older data", both, func(c *computer) Wish {
			return Wish{Action: ActionGoBack, App: app, DataCopy: c.copies()[0].ID()}
		}, "two", "one", "second", "first", switched},
		{"remove", one, ask(Wish{Action: ActionRemove}), "one", "", "first", "first", removed},
		{"remove with data", one, ask(Wish{Action: ActionRemove, DeleteData: true}), "one", "", "first", "", removed},
		{"remove for the bundled one", func(c *computer) { bundled(c); c.do(ActionUpdate); c.note("second") }, func(c *computer) Wish {
			return Wish{Action: ActionRemove, App: app, DataCopy: c.copies()[0].ID()}
		}, "two", "bundled", "second", "first", removed},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			steps := 0
			for at := 1; ; at++ {
				c := newComputer(t)
				test.arrange(c)
				wish := test.wish(c)
				step, killed := c.killAt(wish, at)
				if !killed {
					break
				}
				steps++
				want, note := test.before, test.noteBefore
				if slices.Contains(test.switched, step) {
					want, note = test.after, test.noteAfter
				}
				// Before anything is repaired, the copy that would start after a
				// power cut has to be a whole one that worked, and its own start
				// has to find data that it can read.
				if got := c.says(); got != want {
					t.Errorf("killed at %q: %q would start, want %q", step, got, want)
				}
				startsFirst := at%2 == 0 && want != ""
				if slices.Contains(inDoubt, step) && !startsFirst {
					// It still runs and answers, so the change is finished.
					want, note = test.after, test.noteAfter
				}
				if startsFirst {
					// The computer was off in between.
					if err := c.runtime.Stop(t.Context(), app); err != nil {
						t.Fatal(err)
					}
					if err := appdata.BeforeStart(t.Context(), c.root, c.home, app, c.root); err != nil {
						t.Errorf("killed at %q: before its next start: %v", step, err)
					}
					if err := c.runtime.Start(t.Context(), app, ""); err != nil {
						t.Errorf("killed at %q: its next start: %v", step, err)
					}
				}
				if err := c.apps().Recover(context.Background()); err != nil {
					t.Fatalf("killed at %q: recover: %v", step, err)
				}
				if left := c.leftovers(); len(left) != 0 {
					t.Errorf("killed at %q: left behind %v", step, left)
				}
				if running := c.running(); running != want && !(wish.Action == ActionRemove && running == "") {
					t.Errorf("killed at %q: %q runs, want %q", step, running, want)
				}
				if got := c.noted(); got != note {
					t.Errorf("killed at %q: the note is %q, want %q", step, got, note)
				}
				// And the same wish still works afterwards.
				if want == test.before {
					c.grant(wish)
					if says, note := c.says(), c.noted(); says != test.after || note != test.noteAfter {
						t.Errorf("killed at %q, then done again: %q with %q", step, says, note)
					}
				}
			}
			if steps < 2 {
				t.Fatalf("only %d steps were tried", steps)
			}
			t.Logf("%d places to stop", steps)
		})
	}
}

func ask(wish Wish) func(*computer) Wish {
	wish.App = app
	return func(*computer) Wish { return wish }
}

func (c *computer) note(text string) {
	c.t.Helper()
	writeFiles(c.t, dataIn(c.home), map[string]string{"notes": text})
}

func (c *computer) noted() string {
	c.t.Helper()
	data, err := os.ReadFile(filepath.Join(dataIn(c.home), "notes"))
	if err != nil && !os.IsNotExist(err) {
		c.t.Fatal(err)
	}
	return string(data)
}

func TestAnUpdateThatDoesNotAnswerGivesTheDataBack(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two", "db", "broken")
	if plan := c.plan(Wish{Action: ActionUpdate, App: app}); !plan.Data.Kept || plan.Data.Bytes == 0 {
		t.Fatalf("data = %+v", plan.Data)
	}
	if outcome := c.do(ActionUpdate); !outcome.Returned {
		t.Fatalf("outcome = %+v", outcome)
	}
	if c.running() != "one" || c.data("db") != "1" || c.noted() != "first" || len(c.copies()) != 0 {
		t.Fatalf("running %q, database %s, note %q, copies %v", c.running(), c.data("db"), c.noted(), c.copies())
	}
}

// Whoever typed something into the new one finds it again, and nothing that
// updates by itself makes a second copy of the same.
func TestWhatWasTypedIntoAReleaseThatFailedIsKept(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two", "db", "serves")
	outcome := c.do(ActionUpdate)
	if !outcome.Returned || !strings.Contains(outcome.Sentence, "did not work") || !strings.Contains(outcome.Sentence, "is kept until you delete it") {
		t.Fatalf("outcome = %+v", outcome)
	}
	if c.running() != "one" || c.data("db") != "1" || c.noted() != "first" || !c.keeps("typed into it") || len(c.copies()) != 1 {
		t.Fatalf("running %q, database %s, note %q, copies %+v", c.running(), c.data("db"), c.noted(), c.copies())
	}
	library, err := c.apps().Library(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	kept := library.KeptData[app]
	if len(kept) != 1 || kept[0].Why != appdata.WhyTried || kept[0].Bytes == 0 || kept[0].KeptAt.IsZero() || read(t, filepath.Join(kept[0].Folder, "data", "notes")) != "typed into it" {
		t.Fatalf("the app's page gets %+v", kept)
	}

	again := Wish{Action: ActionUpdate, App: app}
	plan := c.plan(again)
	if !strings.Contains(plan.Blocked, "was tried here on "+at(kept[0].KeptAt)) || !strings.Contains(plan.Blocked, "or delete that copy") || plan.Allow != AllowTryAgain {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrBlocked) || len(c.copies()) != 1 {
		t.Fatalf("it was tried by itself: %v, copies %+v", err, c.copies())
	}
	again.TryAgain = true
	if plan := c.plan(again); plan.Blocked != "" || !plan.NeedsPerson || !strings.Contains(strings.Join(plan.Sentences, " "), "was tried here on") {
		t.Fatalf("plan = %+v", plan)
	}
	// Another release is another matter, and its success deletes no such copy.
	c.offer(3, "three", "db")
	c.do(ActionUpdate)
	c.offer(4, "four", "db")
	c.do(ActionUpdate)
	if c.running() != "four" || !c.keeps("typed into it") {
		t.Fatalf("running %q, copies %+v", c.running(), c.copies())
	}
	c.grant(Wish{Action: ActionRemove, DeleteCopy: kept[0].ID})
	if len(c.mine()) != 0 || c.running() != "four" || c.noted() != "first" {
		t.Fatalf("copies %+v, running %q with %q", c.copies(), c.running(), c.noted())
	}
}

func TestANewAppThatServedAndFailedLeavesWhatWasTyped(t *testing.T) {
	c := newComputer(t)
	c.note("from before")
	c.offer(1, "one", "serves")
	if outcome := c.do(ActionAdd); !strings.Contains(outcome.Sentence, "was not added") || c.look().Origin != "" || c.noted() != "from before" || !c.keeps("typed into it") {
		t.Fatalf("outcome = %+v, note %q, copies %+v", outcome, c.noted(), c.copies())
	}
	if plan := c.plan(Wish{Action: ActionAdd, App: app}); plan.Allow != AllowTryAgain {
		t.Fatalf("plan = %+v", plan)
	}
	c.grant(Wish{Action: ActionRemove, DeleteCopy: c.mine()[0].ID()})
	if plan := c.plan(Wish{Action: ActionAdd, App: app}); plan.Blocked != "" {
		t.Fatalf("plan = %+v", plan)
	}
}

// lacking is a computer without Node and some other things.
func (c *computer) lacking() {
	c.runtime.brought = c.t.TempDir()
	c.runtime.lacks = map[string]Need{
		"node":   {Name: "Node", For: "which shows the app's screens", Bytes: 32064292, Brought: true, Required: true},
		"uv":     {Name: "uv", For: "which it needs to work", Brought: true, Required: true},
		"scan":   {Name: "scan", Required: true},
		"tmux":   {Name: "tmux"},
		"ffmpeg": {Name: "ffmpeg"},
	}
}

func (c *computer) brought(name string) string { return filepath.Join(c.runtime.brought, name) }

func (p Plan) said() string { return strings.Join(p.Sentences, " ") }

// A computer that never had Vrooli on it mostly has no Node either.
func TestNodeComesWithTheFirstAppThatNeedsIt(t *testing.T) {
	const beforehand = "Also gets Node, 30 MB, which shows the app's screens."
	c := newComputer(t)
	c.lacking()
	c.offer(1, "one")
	if plan := c.plan(Wish{Action: ActionAdd, App: app}); strings.Contains(plan.said(), "Also gets") {
		t.Fatalf("it names what the app does not need: %q", plan.said())
	}
	c.do(ActionAdd)
	if there(c.brought("node")) {
		t.Fatal("Node was fetched for an app that does not need it")
	}

	c.offer(2, "two", "needs node", "db")
	plan := c.plan(Wish{Action: ActionUpdate, App: app})
	if !strings.Contains(plan.said(), beforehand) {
		t.Fatalf("the plan does not say it: %q", plan.said())
	}
	must(t, os.Remove(c.runtime.state+".stopped"))
	for want, breaks := range map[string]func(bool){
		"has the internet":       func(on bool) { c.runtime.offline = on },
		"not enough room on the": func(on bool) { c.runtime.full = on },
	} {
		breaks(true)
		_, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil)
		breaks(false)
		var more *DetailError
		if err == nil || !strings.Contains(err.Error(), "Node") || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "Nothing was changed") || !errors.As(err, &more) || strings.Contains(err.Error(), more.Detail.Error()) {
			t.Fatalf("err = %v", err)
		}
		if c.running() != "one" || there(c.runtime.state+".stopped") || len(c.copies()) != 0 || c.look().Installed.ReleasedAt.Day() != 1 || len(c.leftovers()) != 0 {
			t.Fatalf("it was touched: running %q, copies %+v, left %v", c.running(), c.copies(), c.leftovers())
		}
	}
	if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
	if c.running() != "two" || read(t, c.brought("node")) != "true" {
		t.Fatalf("running %q; the one from before ran while Node came: %s", c.running(), read(t, c.brought("node")))
	}
	if plan := c.plan(Wish{Action: ActionGoBack, App: app}); strings.Contains(plan.said(), "Also gets") {
		t.Fatalf("Node is here already: %q", plan.said())
	}

	// Going back works too when Node is gone, and says so first.
	c.offer(3, "three")
	c.do(ActionUpdate)
	must(t, os.Remove(c.brought("node")))
	if plan := c.plan(Wish{Action: ActionGoBack, App: app}); !strings.Contains(plan.said(), beforehand) {
		t.Fatalf("the plan does not say it: %q", plan.said())
	}
	c.do(ActionGoBack)
	if c.running() != "two" || !there(c.brought("node")) {
		t.Fatalf("running %q", c.running())
	}
}

// Several apps are agreed to together, and the first one brings Node.
func TestAPlanStillHoldsAfterAnotherAppBroughtNode(t *testing.T) {
	c := newComputer(t)
	c.lacking()
	c.offer(1, "one", "needs node")
	plan := c.plan(Wish{Action: ActionAdd, App: app})
	must(t, os.WriteFile(c.brought("node"), nil, 0o600))
	if now := c.plan(plan.Wish); now.said() == plan.said() {
		t.Fatalf("Node makes no difference: %q", now.said())
	}
	if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
}

func TestAdditionalDownloadsNeedAnotherPlan(t *testing.T) {
	c := newComputer(t)
	c.lacking()
	c.offer(1, "one")
	c.do(ActionAdd)
	c.offer(2, "two", "needs node", "needs uv")
	must(t, os.WriteFile(c.brought("node"), nil, 0o600))
	plan := c.plan(Wish{Action: ActionUpdate, App: app})
	must(t, os.Remove(c.brought("node")))
	if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("an extra download was accepted: %v", err)
	}
	if c.running() != "one" || there(c.brought("node")) || there(c.brought("uv")) {
		t.Fatal("the existing app or its tools changed")
	}
	// Signing off both and then getting just one is fine.
	plan = c.plan(plan.Wish)
	must(t, os.WriteFile(c.brought("uv"), nil, 0o600))
	if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
	if c.running() != "two" || !there(c.brought("node")) {
		t.Fatal("the approved update did not finish")
	}
}

func TestThePlanSaysWhatThisComputerLacks(t *testing.T) {
	c := newComputer(t)
	c.lacking()
	c.offer(1, "one", "needs uv", "needs tmux", "needs ffmpeg")
	plan := c.plan(Wish{Action: ActionAdd, App: app})
	for _, want := range []string{"Also gets uv, which it needs to work.", "A part of it uses tmux and ffmpeg, which this computer does not have. Everything else works without."} {
		if !strings.Contains(plan.said(), want) {
			t.Errorf("the plan does not say %q: %q", want, plan.said())
		}
	}
	c.offer(2, "two", "needs scan", "needs node")
	plan = c.plan(Wish{Action: ActionAdd, App: app})
	if plan.Blocked != "It needs scan, which this computer does not have and Vrooli cannot bring. Install that first, then try again." || plan.Sentences != nil {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrBlocked) || there(c.brought("node")) {
		t.Fatalf("err = %v", err)
	}
	must(t, os.WriteFile(c.brought("scan"), nil, 0o600))
	c.do(ActionAdd)
}

// Without its description nobody knows what the app needs, so nobody is asked
// to agree to it.
func TestThereIsNoPlanWithoutTheDescription(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.site.Close()
	if plan := c.plan(Wish{Action: ActionAdd, App: app}); !strings.Contains(plan.Blocked, "does not answer right now") || strings.Contains(plan.Blocked, "dial") {
		t.Fatalf("plan = %+v", plan)
	}
}

// The same examples as in scenarios/vrooli-onboarding/ui/src/lib/lib.test.ts: a
// person reads both, about the same copy.
func TestASizeReadsLikeOnTheScreens(t *testing.T) {
	const mb, gb = 1 << 20, 1 << 30
	for bytes, want := range map[float64]string{40_000: "less than 1 MB", mb: "1 MB", 3_000_000: "3 MB", 9.7 * mb: "10 MB", 12 * mb: "10 MB", 305 * mb: "305 MB", 306 * mb: "305 MB",
		1023 * mb: "1 GB", gb: "1 GB", 1.2 * gb: "1.2 GB", 1.25 * gb: "1.3 GB", 9.96 * gb: "10 GB", 46.4 * gb: "46 GB"} {
		if got := Size(uint64(bytes)); got != want {
			t.Errorf("%.0f bytes read %q, want %q", bytes, got, want)
		}
	}
}

const smallDiskEnv = "APPINSTALL_TEST_SMALL_DISK"

// This one fills a real disk, a small one of its own.
func TestADiskThatFillsUpInTheMiddleLosesNothing(t *testing.T) {
	if os.Getenv(smallDiskEnv) == "" {
		small := t.TempDir()
		command := exec.Command("bwrap", "--dev-bind", "/", "/", "--size", strconv.Itoa(16<<20), "--tmpfs", small, "--setenv", "TMPDIR", small, "--setenv", "GOTMPDIR", small, "--setenv", smallDiskEnv, "1",
			os.Args[0], "-test.run=^TestADiskThatFillsUpInTheMiddleLosesNothing$", "-test.v")
		output, err := command.CombinedOutput()
		if !strings.Contains(string(output), "=== RUN") {
			t.Skipf("this computer cannot make a small disk: %v %s", err, output)
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		return
	}
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two", "db", "fills")
	c.runtime.filler = filepath.Join(os.Getenv("TMPDIR"), "filler")
	outcome, err := c.try(ActionUpdate)
	var more *DetailError
	if err == nil || !strings.HasPrefix(err.Error(), "The disk is full, so Vrooli could not finish. Make 50 MB of room") || !errors.As(err, &more) || !errors.Is(more.Detail, syscall.ENOSPC) {
		t.Fatalf("outcome = %+v, err = %v", outcome, err)
	}
	if _, err := c.try(ActionUpdate); err == nil || !strings.HasPrefix(err.Error(), "The disk is full") {
		t.Fatalf("the second time: %v", err)
	}
	must(t, os.Remove(c.runtime.filler))
	if _, err := c.apps().Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.running() != "one" || c.data("db") != "1" || c.noted() != "first" || len(c.leftovers()) != 0 {
		t.Fatalf("running %q, database %s, note %q, left %v", c.running(), c.data("db"), c.noted(), c.leftovers())
	}
}

// Going back to older data keeps the newer data as a copy too. That release did
// work, so it may come again without a question.
func TestAReleaseThatAPersonWentBackFromWasNotAFailure(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	c.offer(2, "two", "db")
	c.do(ActionUpdate)
	c.note("second")
	c.grant(Wish{Action: ActionGoBack, DataCopy: c.copies()[0].ID()})
	if mine := c.mine(); len(mine) != 1 || mine[0].Why != appdata.WhyReplaced {
		t.Fatalf("copies %+v", mine)
	}
	if plan := c.plan(Wish{Action: ActionUpdate, App: app}); plan.Blocked != "" {
		t.Fatalf("plan = %+v", plan)
	}
}

// Not knowing is not the same as knowing that there is none.
func TestAListThatCannotBeReadIsNotAnAppThatIsNotOffered(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	other := Wish{Action: ActionAdd, App: "another-app"}
	if plan := c.plan(other); plan.Blocked != "This app is not on offer." {
		t.Fatalf("plan = %+v", plan)
	}
	c.site.URL = "http://127.0.0.1:1" // Nobody is there.
	if _, err := c.apps().Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if plan := c.plan(other); !strings.Contains(plan.Blocked, "cannot be read right now") {
		t.Fatalf("plan = %+v", plan)
	}
	// What the last good list has can still be planned.
	if plan := c.plan(Wish{Action: ActionAdd, App: app}); plan.Blocked != "" {
		t.Fatalf("plan = %+v", plan)
	}
	fresh := newComputer(t)
	if plan := fresh.plan(other); !strings.Contains(plan.Blocked, "cannot be read right now") {
		t.Fatalf("plan = %+v", plan)
	}
}

// What was given up is given up, also when it answers after all: the person is
// told that they have the one from before.
func TestAReleaseThatAnswersTooLateIsNotTheOneInUse(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("first")
	if err := c.runtime.Start(t.Context(), app, ""); err != nil {
		t.Fatal(err)
	}
	c.offer(2, "two", "slow")
	if outcome := c.do(ActionUpdate); !outcome.Returned || c.running() != "one" || c.noted() != "first" {
		t.Fatalf("outcome = %+v, running %q with %q", outcome, c.running(), c.noted())
	}
}

func TestGoingBackNeverDropsNewerDataByItself(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two", "db")
	c.do(ActionUpdate)
	c.note("second")

	plan := c.plan(Wish{Action: ActionGoBack, App: app})
	said := strings.Join(plan.Sentences, " ")
	if len(plan.Data.Copies) != 1 || !strings.Contains(said, "may not be able to read") || !strings.Contains(said, "There is a copy from "+at(plan.Data.Copies[0].KeptAt)) {
		t.Fatalf("plan = %+v", plan)
	}
	// The earlier one cannot read the newer data, so the newer one is back.
	if outcome := c.do(ActionGoBack); !outcome.Returned || c.running() != "two" || c.noted() != "second" {
		t.Fatalf("outcome = %+v, running %q with %q", outcome, c.running(), c.noted())
	}
	older := Wish{Action: ActionGoBack, DataCopy: plan.Data.Copies[0].ID}
	c.grant(older)
	if c.running() != "one" || c.noted() != "first" || c.data("db") != "1" {
		t.Fatalf("running %q with %q", c.running(), c.noted())
	}
	// What was made with the newer one waits there.
	plan = c.plan(Wish{Action: ActionGoBack, App: app})
	if len(plan.Data.Copies) != 1 {
		t.Fatalf("data = %+v", plan.Data)
	}
	c.grant(Wish{Action: ActionGoBack, DataCopy: plan.Data.Copies[0].ID})
	if c.running() != "two" || c.noted() != "second" {
		t.Fatalf("running %q with %q", c.running(), c.noted())
	}
}

func TestSeveralOlderCopiesAreOfferedInOneSentence(t *testing.T) {
	now := time.Now()
	plan := Plan{Data: &DataPlan{Copies: []DataCopy{{KeptAt: now}, {KeptAt: now.Add(-time.Hour)}}}}
	plan.sayReadable()
	if len(plan.Sentences) != 1 || !strings.Contains(plan.Sentences[0], "2 copies") || !strings.Contains(plan.Sentences[0], at(now)) {
		t.Fatalf("it says %q", plan.Sentences)
	}
}

func TestOnlyTheDataCanGoBack(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two")
	c.do(ActionUpdate)
	c.note("second")
	copyOfFirst := c.copies()[0].ID()
	c.do(ActionGoBack)
	if c.running() != "one" || c.noted() != "second" {
		t.Fatalf("running %q with %q", c.running(), c.noted())
	}
	c.grant(Wish{Action: ActionGoBack, DataCopy: copyOfFirst})
	if c.running() != "one" || c.noted() != "first" || c.look().Previous == nil {
		t.Fatalf("running %q with %q, %+v", c.running(), c.noted(), c.look())
	}
}

func TestCopiesOfDataGoAfterTheNextGoodUpdate(t *testing.T) {
	c := newComputer(t)
	for day := 1; day <= 4; day++ {
		c.offer(day, strconv.Itoa(day))
		if day == 1 {
			c.do(ActionAdd)
		} else {
			c.do(ActionUpdate)
		}
		c.note(strconv.Itoa(day))
	}
	copies := c.copies()
	if len(copies) != 1 || copies[0].Release != c.look().Previous.ID {
		t.Fatalf("copies = %+v", copies)
	}
}

func TestTheFirstAddLeavesNoCopyOfData(t *testing.T) {
	c := newComputer(t)
	c.note("from before")
	c.offer(1, "one")
	c.do(ActionAdd)
	if len(c.copies()) != 0 || c.noted() != "from before" {
		t.Fatalf("copies %v, note %q", c.copies(), c.noted())
	}
}

func TestWithoutRoomForACopyOnlyAPersonGoesOn(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two")
	c.do(ActionUpdate)
	older := c.copies()[0].ID()
	c.offer(3, "three")
	c.room = roomLeft
	for _, action := range []Action{ActionUpdate, ActionGoBack} {
		plan := c.plan(Wish{Action: action, App: app})
		if !strings.Contains(plan.Blocked, "not enough room to copy what you made") || plan.Allow != AllowWithoutCopy || plan.Data != nil {
			t.Fatalf("%s: plan = %+v", action, plan)
		}
		if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrBlocked) {
			t.Fatalf("%s without a yes: %v", action, err)
		}
	}
	if c.running() != "two" || c.noted() != "first" {
		t.Fatalf("running %q with %q", c.running(), c.noted())
	}
	if plan := c.plan(Wish{Action: ActionGoBack, App: app, DataCopy: older}); !strings.Contains(plan.Blocked, "not enough room") || plan.Allow != "" {
		t.Fatalf("plan = %+v", plan)
	}
	anyway := Wish{Action: ActionUpdate, App: app, WithoutCopy: true}
	plan := c.plan(anyway)
	if plan.Blocked != "" || plan.Allow != "" || plan.Data.Kept || !strings.Contains(strings.Join(plan.Sentences, " "), "may be changed and cannot be put back") {
		t.Fatalf("plan = %+v", plan)
	}
	// Room that came or went since is another plan.
	c.room = 1 << 40
	if _, err := c.apps().Apply(t.Context(), plan.Wish, plan.Digest, nil); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("err = %v", err)
	}
	c.room = roomLeft
	c.grant(anyway)
	if c.running() != "three" || c.noted() != "first" {
		t.Fatalf("running %q with %q", c.running(), c.noted())
	}
}

func TestGoingBackWithoutACopyDistinguishesTheAppFromItsData(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two", "serves")
	c.room = roomLeft
	outcome := c.grant(Wish{Action: ActionUpdate, App: app, WithoutCopy: true})
	if !outcome.Returned || !strings.Contains(outcome.Sentence, "without a copy") || c.running() != "one" || c.noted() != "typed into it" {
		t.Fatalf("recovered %+v, running %q with %q", outcome, c.running(), c.noted())
	}
}

func TestLeftOverDataIsAsDearAsAnyOther(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "broken")
	c.note("from before")
	c.room = roomLeft
	if plan := c.plan(Wish{Action: ActionAdd, App: app}); plan.Allow != AllowWithoutCopy {
		t.Fatalf("plan = %+v", plan)
	}
	c.room = 1 << 40
	plan := c.plan(Wish{Action: ActionAdd, App: app})
	if said := strings.Join(plan.Sentences, " "); len(plan.Sentences) != 2 || !strings.Contains(said, "temporary recovery copy before") || strings.Count(said, "uses your saved data") != 1 {
		t.Fatalf("plan = %q", said)
	}
	c.do(ActionAdd)
	if c.noted() != "from before" {
		t.Fatalf("note %q", c.noted())
	}
	// With nothing to lose, nobody is asked about it.
	empty := newComputer(t)
	empty.offer(1, "one")
	empty.room = roomLeft
	if plan := empty.plan(Wish{Action: ActionAdd, App: app}); plan.Blocked != "" || len(plan.Sentences) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
}

// mine are the copies of data that only a person deletes.
func (c *computer) mine() []appdata.Copy {
	c.t.Helper()
	return slices.DeleteFunc(c.copies(), func(kept appdata.Copy) bool { return !kept.Mine() })
}

// keeps reports whether a copy that only a person deletes has this note.
func (c *computer) keeps(note string) bool {
	c.t.Helper()
	return slices.ContainsFunc(c.mine(), func(kept appdata.Copy) bool {
		data, _ := os.ReadFile(filepath.Join(c.appDir(), kept.ID(), "data", "notes"))
		return string(data) == note
	})
}

func TestWorkThatWasSetAsideStaysThroughLaterUpdates(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	c.note("first")
	c.offer(2, "two", "db")
	c.do(ActionUpdate)
	c.note("a week of work")
	c.grant(Wish{Action: ActionGoBack, DataCopy: c.copies()[0].ID()})
	c.offer(3, "three", "db")
	c.do(ActionUpdate)
	c.offer(4, "four", "db")
	c.do(ActionUpdate)
	if err := c.apps().Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !c.keeps("a week of work") {
		t.Fatalf("copies = %+v", c.copies())
	}
	library, err := c.apps().Library(t.Context())
	if err != nil || len(library.KeptData[app]) != 1 || !library.KeptData[app][0].Mine {
		t.Fatalf("kept = %+v, %v", library.KeptData, err)
	}
	// The release that left it is gone, and the later one here can read it.
	c.grant(Wish{Action: ActionGoBack, DataCopy: library.KeptData[app][0].ID})
	if c.running() != "four" || c.noted() != "a week of work" || !c.keeps("first") {
		t.Fatalf("running %q with %q", c.running(), c.noted())
	}
}

func TestWorkDoneWhileNobodyWatchedTheUpdateIsNotLost(t *testing.T) {
	for _, stillRuns := range []bool{true, false} {
		t.Run(fmt.Sprintf("still runs %v", stillRuns), func(t *testing.T) {
			for at := 1; ; at++ {
				c := newComputer(t)
				c.offer(1, "one", "db")
				c.do(ActionAdd)
				c.note("first")
				c.offer(2, "two", "db")
				step, killed := c.killAt(Wish{Action: ActionUpdate, App: app}, at)
				if !killed {
					t.Fatal("it was never stopped after the answer")
				}
				if step != "answered" {
					continue
				}
				c.note("made since")
				if !stillRuns {
					if err := c.runtime.Stop(t.Context(), app); err != nil {
						t.Fatal(err)
					}
				}
				if err := c.apps().Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if stillRuns && (c.says() != "two" || c.running() != "two" || c.noted() != "made since") {
					t.Fatalf("says %q, running %q with %q", c.says(), c.running(), c.noted())
				}
				if !stillRuns && (c.running() != "one" || c.noted() != "first" || !c.keeps("made since")) {
					t.Fatalf("running %q with %q, copies %+v", c.running(), c.noted(), c.copies())
				}
				return
			}
		})
	}
}

func TestDataOnAnotherDiskComesBackToo(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	c.note("first")
	disk, outside := t.TempDir(), t.TempDir()
	if err := errors.Join(os.Rename(dataIn(c.home), filepath.Join(disk, "moved")), os.Symlink(filepath.Join(disk, "moved"), dataIn(c.home)),
		os.Symlink(outside, filepath.Join(dataIn(c.home), "photos"))); err != nil {
		t.Skip("this system makes no links")
	}
	c.offer(2, "two", "db", "broken")
	plan := c.plan(Wish{Action: ActionUpdate, App: app})
	if !plan.Data.Kept || plan.Data.Bytes == 0 || !strings.Contains(strings.Join(plan.Sentences, " "), "Links in it lead to "+outside) {
		t.Fatalf("plan = %+v", plan)
	}
	if outcome := c.do(ActionUpdate); !outcome.Returned || c.running() != "one" || c.data("db") != "1" || c.noted() != "first" {
		t.Fatalf("outcome = %+v, running %q, database %s", outcome, c.running(), c.data("db"))
	}
	plan = c.plan(Wish{Action: ActionRemove, App: app, DeleteData: true})
	said := strings.Join(plan.Sentences, " ")
	for _, want := range []string{"includes what you moved to " + filepath.Join(disk, "moved"), "lead to " + outside + ". What is there is not deleted", "They are in Secrets Manager"} {
		if !strings.Contains(said, want) {
			t.Errorf("the plan does not say %q: %q", want, said)
		}
	}

	if err := os.Rename(filepath.Join(disk, "moved"), filepath.Join(disk, "unplugged")); err != nil {
		t.Fatal(err)
	}
	c.offer(3, "three", "db")
	for _, wish := range []Wish{{Action: ActionUpdate}, {Action: ActionRemove, DeleteData: true}} {
		wish.App = app
		if plan := c.plan(wish); !strings.Contains(plan.Blocked, "Connect it first") {
			t.Errorf("%+v: plan = %+v", wish, plan)
		}
	}
	c.do(ActionRemove) // That touches no data.
	if got := read(t, filepath.Join(disk, "unplugged", "notes")); got != "first" {
		t.Fatalf("note %q", got)
	}
}

func TestRemovingKeepsACopyThatIsAPersonsUntilTheyDeleteIt(t *testing.T) {
	arrange := func(t *testing.T) *computer {
		c := newComputer(t)
		c.offer(1, "one", "db")
		c.do(ActionAdd)
		c.note("first")
		c.offer(2, "two", "db")
		c.do(ActionUpdate)
		c.note("a week of work")
		c.grant(Wish{Action: ActionGoBack, DataCopy: c.copies()[0].ID()})
		return c
	}
	c := arrange(t)
	if said := strings.Join(c.plan(Wish{Action: ActionRemove, App: app}).Sentences, " "); !strings.Contains(said, "These older copies of it stay until you delete them") {
		t.Fatalf("plan = %q", said)
	}
	c.do(ActionRemove)
	if err := c.apps().Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.look().Origin != "" || !c.keeps("a week of work") || len(c.copies()) != 1 || len(c.leftovers()) != 0 {
		t.Fatalf("copies %+v, left %v", c.copies(), c.leftovers())
	}
	gone := Wish{Action: ActionRemove, App: app, DeleteCopy: c.copies()[0].ID()}
	if said := strings.Join(c.plan(gone).Sentences, " "); !strings.Contains(said, "This cannot be undone") {
		t.Fatalf("plan = %q", said)
	}
	c.grant(gone)
	if len(c.copies()) != 0 || c.noted() != "first" {
		t.Fatalf("copies %+v, note %q", c.copies(), c.noted())
	}

	c = arrange(t)
	everything := Wish{Action: ActionRemove, App: app, DeleteData: true}
	if said := strings.Join(c.plan(everything).Sentences, " "); !strings.Contains(said, "The older copies of it are deleted too, from: "+at(c.mine()[0].KeptAt)) {
		t.Fatalf("plan = %q", said)
	}
	c.grant(everything)
	if _, err := os.Stat(c.appDir()); !os.IsNotExist(err) || c.noted() != "" {
		t.Fatalf("left %v, note %q", c.leftovers(), c.noted())
	}
}

// givenUp makes the app one that was marked as failed while it still lives.
func (c *computer) givenUp() {
	c.t.Helper()
	if err := errors.Join(os.WriteFile(c.runtime.state+".failed", nil, 0o600), os.RemoveAll(c.runtime.state+".stopped")); err != nil {
		c.t.Fatal(err)
	}
}

func TestAnAppThatWasGivenUpIsStoppedToo(t *testing.T) {
	stopped := func(c *computer) {
		c.t.Helper()
		if onRecord, err := os.ReadFile(c.runtime.state + ".stopped"); err != nil || string(onRecord) != "true" {
			c.t.Errorf("stopped with the change on record: %q, %v", onRecord, err)
		}
	}
	for _, action := range []Action{ActionUpdate, ActionRemove} {
		t.Run(string(action), func(t *testing.T) {
			c := newComputer(t)
			c.offer(1, "one")
			c.do(ActionAdd)
			c.offer(2, "two")
			c.givenUp()
			for at := 1; ; at++ {
				step, killed := c.killAt(Wish{Action: action, App: app}, at)
				if !killed {
					t.Fatal("it was not stopped at all")
				}
				if step == "old stopped" || step == "stopped to remove" {
					stopped(c)
					return
				}
				if err := c.apps().Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err := c.runtime.Start(t.Context(), app, ""); err != nil {
					t.Fatal(err)
				}
				c.givenUp()
			}
		})
	}
	t.Run("recover", func(t *testing.T) {
		c := newComputer(t)
		c.offer(1, "one")
		c.do(ActionAdd)
		c.givenUp()
		if err := c.apps().dataOf(app).WriteTry(appdata.Try{Release: "2.0.0-abc", Started: true}); err != nil {
			t.Fatal(err)
		}
		if err := c.apps().Recover(t.Context()); err != nil {
			t.Fatal(err)
		}
		stopped(c)
	})
}

func TestThePlanNamesDataThatIsKeptElsewhere(t *testing.T) {
	c := newComputer(t)
	writeFiles(t, filepath.Join(c.root, "resources", "ledger"), map[string]string{"resource.json": `{"display_name":"Ledger","job":"store"}`})
	c.offer(1, "one")
	c.do(ActionAdd)
	// The installed copy is what counts, whatever its files say about change.
	writeFiles(t, c.look().path(c), map[string]string{".vrooli/service.json": `{"service":{"name":"alpha"},"components":{"api":{}},"dependencies":{"resources":{"ledger":{"enabled":true}}}}`})
	c.offer(2, "two")
	plan := c.plan(Wish{Action: ActionUpdate, App: app, SetMineAside: true})
	if !strings.Contains(strings.Join(plan.Sentences, " "), "What it keeps in Ledger is not copied") {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestAChangedCopyIsKeptBesideTheNewOne(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "db")
	c.do(ActionAdd)
	first := c.look()
	writeFiles(t, first.path(c), map[string]string{"extra": "mine"})
	c.note("first")
	c.offer(2, "two", "db")
	if _, err := c.try(ActionUpdate); !errors.Is(err, ErrBlocked) {
		t.Fatalf("without being asked: %v", err)
	}
	aside := Wish{Action: ActionUpdate, SetMineAside: true}
	c.grant(aside)
	second := c.look()
	writeFiles(t, second.path(c), map[string]string{"extra": "mine", "more": "mine"})
	c.note("second")
	c.offer(3, "three", "db")
	c.grant(aside)
	c.note("third")
	c.offer(4, "four", "db")
	c.do(ActionUpdate)
	c.offer(5, "five", "db")
	c.do(ActionUpdate)
	if err := c.apps().Recover(t.Context()); err != nil {
		t.Fatal(err)
	}

	got := c.look()
	if len(got.SetAside) != 2 || got.ChangedFileCount != 0 || len(c.leftovers()) != 0 {
		t.Fatalf("set aside %+v, left %v", got.SetAside, c.leftovers())
	}
	counts := map[string]int{}
	for _, mine := range got.SetAside {
		counts[mine.ID] = mine.ChangedFileCount
		if mine.SetAsideAt.IsZero() || read(t, filepath.Join(c.appDir(), mine.ID, "extra")) != "mine" {
			t.Errorf("set aside = %+v", mine)
		}
	}
	if counts[first.Installed.ID] != 1 || counts[second.Installed.ID] != 2 {
		t.Fatalf("counts = %v", counts)
	}

	back := Wish{Action: ActionGoBack, App: app, Release: first.Installed.ID}
	plan := c.plan(back)
	if len(plan.Data.Copies) != 1 || !strings.Contains(strings.Join(plan.Sentences, " "), "You changed 1 file of that one, so Vrooli has not checked it.") {
		t.Fatalf("plan = %+v", plan)
	}
	back.DataCopy = plan.Data.Copies[0].ID
	c.grant(back)
	if c.running() != "one" || c.noted() != "first" || c.data("db") != "1" {
		t.Fatalf("running %q with %q", c.running(), c.noted())
	}
	if got := c.look(); got.ChangedFileCount != 1 || got.Update != UpdateChangedHere || len(got.SetAside) != 1 {
		t.Fatalf("back on the changed one: %+v", got)
	}

	gone := Wish{Action: ActionRemove, Release: second.Installed.ID}
	if plan := c.plan(Wish{Action: ActionRemove, App: app, Release: second.Installed.ID}); !strings.Contains(strings.Join(plan.Sentences, " "), "with your changes to 2 files") {
		t.Fatalf("plan = %+v", plan)
	}
	c.grant(gone)
	if got := c.look(); len(got.SetAside) != 0 || c.running() != "one" || len(c.leftovers()) != 0 {
		t.Fatalf("set aside %+v, running %q, left %v", got.SetAside, c.running(), c.leftovers())
	}
	c.do(ActionRemove)
	if len(c.leftovers()) != 0 || len(c.mine()) != 1 {
		t.Fatalf("left behind: %v, copies %+v", c.leftovers(), c.copies())
	}
}

func TestThePlanSaysWhatOnlyAPersonMayAgreeTo(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("first")
	first := c.look()
	c.offer(2, "two")
	c.do(ActionUpdate)
	older := c.copies()[0].ID()
	c.offer(3, "three")
	for _, wish := range []Wish{{Action: ActionUpdate}, {Action: ActionGoBack}, {Action: ActionRemove}} {
		wish.App = app
		if plan := c.plan(wish); plan.NeedsPerson || plan.Blocked != "" {
			t.Errorf("an agent may do this: %+v", plan)
		}
	}
	writeFiles(t, first.path(c), map[string]string{"extra": "mine"})
	c.do(ActionUpdate) // Now the changed copy is set aside.
	for _, wish := range []Wish{
		{Action: ActionRemove}, // It deletes the changed copy.
		{Action: ActionRemove, DeleteData: true}, {Action: ActionRemove, Release: first.Installed.ID}, {Action: ActionRemove, DeleteCopy: c.copies()[0].ID()},
		{Action: ActionGoBack, Release: first.Installed.ID}, {Action: ActionUpdate, SetMineAside: true}, {Action: ActionUpdate, WithoutCopy: true},
	} {
		wish.App = app
		if plan := c.plan(wish); !plan.NeedsPerson {
			t.Errorf("only a person may agree to this: %+v", plan)
		}
	}
	if !(Wish{Action: ActionGoBack, App: app, DataCopy: older}).needsPerson() || !(Wish{Action: ActionRemove, App: app, DataCopy: older}).needsPerson() {
		t.Error("only a person may agree to older data")
	}
}

func TestAChangeToAReleaseThatIsNotUsedIsKeptToo(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	first := c.look()
	c.offer(2, "two")
	c.do(ActionUpdate)
	writeFiles(t, first.path(c), map[string]string{"extra": "mine"})
	c.offer(3, "three")
	c.do(ActionUpdate)
	if got := c.look(); len(got.SetAside) != 1 || got.SetAside[0].ID != first.Installed.ID {
		t.Fatalf("set aside = %+v", got.SetAside)
	}
}

func TestRecoveryPreservesAnEmptyFolderChange(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one", "cafe/places/空/")
	c.do(ActionAdd)
	first := c.look()
	if first.ChangedFileCount != 0 {
		t.Fatalf("a packaged empty folder counts as a user change: %v", first.ChangedFiles)
	}
	root := first.path(c)
	before := filepath.Join(root, "cafe", "places", "空")
	after := filepath.Join(root, "cafe", "places", "other")
	must(t, os.Rename(before, after))
	if got := c.look(); !slices.Equal(got.ChangedFiles, []string{"cafe/places/other/", "cafe/places/空/"}) {
		t.Fatalf("changed = %v", got.ChangedFiles)
	}
	must(t, os.Rename(after, before))
	c.offer(2, "two")
	c.do(ActionUpdate)
	must(t, os.Mkdir(after, 0o700))
	c.offer(3, "three")
	c.do(ActionUpdate)
	must(t, c.apps().Recover(t.Context()))
	must(t, c.apps().Recover(t.Context()))
	if got := c.look(); len(got.SetAside) != 1 || got.SetAside[0].ID != first.Installed.ID || !there(after) {
		t.Fatalf("the changed release was lost: %v", got.SetAside)
	}
}

func TestAChangedCopyOfTheOneOnOfferIsNotReplaced(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	c.offer(2, "two")
	c.do(ActionUpdate)
	writeFiles(t, c.look().path(c), map[string]string{"extra": "mine"})
	c.do(ActionGoBack)
	if plan := c.plan(Wish{Action: ActionUpdate, App: app}); !strings.Contains(plan.Blocked, "You changed a copy of that one") {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestAWishCannotAskForWhatItsActionDoesNotDo(t *testing.T) {
	c := newComputer(t)
	for _, wish := range []Wish{
		{Action: ActionAdd, SetMineAside: true}, {Action: ActionGoBack, SetMineAside: true}, {Action: ActionGoBack, TryAgain: true}, {Action: ActionRemove, TryAgain: true}, {Action: ActionUpdate, DeleteData: true},
		{Action: ActionUpdate, Release: "1.0.0-abc"}, {Action: ActionRemove, DeleteData: true, DataCopy: "data-1"},
		{Action: ActionRemove, DeleteData: true, Release: "1.0.0-abc"}, {Action: ActionRemove, DeleteData: true, DeleteCopy: "data-1"}, {Action: ActionRemove, WithoutCopy: true},
		{Action: ActionGoBack, DeleteCopy: "data-1"}, {Action: ActionGoBack, WithoutCopy: true, DataCopy: "data-1"}, {Action: ActionGoBack, Release: "../other"}, {Action: "burn"},
	} {
		wish.App = app
		if _, err := c.apps().Plan(t.Context(), wish); err == nil {
			t.Errorf("accepted %+v", wish)
		}
		if _, err := wish.arguments(); err == nil {
			t.Errorf("would ask the command for %+v", wish)
		}
	}
}

// opens gives this user everything back, so that the test can be cleaned up.
func (c *computer) opens() {
	c.t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		c.t.Skip("nothing can be closed to this user")
	}
	c.t.Cleanup(func() {
		_ = filepath.WalkDir(c.home, func(path string, _ os.DirEntry, _ error) error {
			_ = os.Chmod(path, 0o700)
			return nil
		})
	})
}

func (c *computer) blocked(wish Wish, says ...string) {
	c.t.Helper()
	plan := c.plan(wish)
	for _, want := range append(says, "Give yourself access") {
		if !strings.Contains(plan.Blocked, want) {
			c.t.Errorf("%s: %q does not say %q", wish.Action, plan.Blocked, want)
		}
	}
	if strings.Contains(plan.Blocked, "denied") {
		c.t.Errorf("%s: %q", wish.Action, plan.Blocked)
	}
}

func TestAClosedFolderInTheDataStopsChangesAndNotTheRemoval(t *testing.T) {
	c := newComputer(t)
	c.opens()
	c.offer(1, "one", "closes")
	c.do(ActionAdd)
	c.note("mine")
	c.offer(2, "two")
	zz := filepath.Join(dataIn(c.home), "zz")
	c.blocked(Wish{Action: ActionUpdate, App: app}, zz)
	c.blocked(Wish{Action: ActionRemove, App: app, DeleteData: true}, zz, "leave what you made where it is")
	if c.running() != "one" || c.noted() != "mine" {
		t.Errorf("the app that ran is %q with %q", c.running(), c.noted())
	}
	// One that can be read can still be one that cannot be deleted.
	if err := os.Chmod(filepath.Join(zz, "inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.blocked(Wish{Action: ActionRemove, App: app, DeleteData: true}, zz, "leave what you made where it is")
	c.do(ActionRemove)
	if c.look().Origin != "" || c.noted() != "mine" || !there(filepath.Join(zz, "inside")) {
		t.Error("the app is not gone, or what was made with it is")
	}
}

func TestAReleaseThatClosesAFolderIsStillTakenBack(t *testing.T) {
	c := newComputer(t)
	c.opens()
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("mine")
	c.offer(2, "two", "closes", "broken")
	if outcome := c.do(ActionUpdate); !outcome.Returned {
		t.Errorf("%+v", outcome)
	}
	if c.running() != "one" || c.noted() != "mine" || there(filepath.Join(dataIn(c.home), "zz")) {
		t.Errorf("%q runs with %q", c.running(), c.noted())
	}
	c.do(ActionRemove)
	if c.noted() != "mine" {
		t.Error("what was made is gone")
	}
}

// The new release took the whole folder for itself, so nothing can be put back.
// Then what is there stays, and so does the copy from before.
func TestAnAppCanGoWhenItsUpdateCannotBeTakenBack(t *testing.T) {
	c := newComputer(t)
	c.opens()
	c.offer(1, "one")
	c.do(ActionAdd)
	c.note("mine")
	c.offer(2, "two", "takes", "broken")
	if _, err := c.try(ActionUpdate); err == nil || !strings.Contains(err.Error(), "Give yourself access") {
		t.Fatalf("%v", err)
	}
	remove := Wish{Action: ActionRemove, App: app}
	if plan := c.plan(remove); !strings.Contains(plan.said(), "These older copies of it stay until you delete them") || strings.Contains(plan.said(), "made before updates are deleted") {
		t.Errorf("the plan does not name the copy that stays: %q", plan.said())
	}
	c.do(ActionRemove) // The first yes counts.
	if c.look().Origin != "" || !c.keeps("mine") || !there(filepath.Join(dataIn(c.home), "inside")) {
		t.Error("the app is still there, or something that was made with it is not")
	}
}

func TestStoredShapeIsPinned(t *testing.T) {
	store, err := StateFormat()
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Schemas[store.Write]; got != addedAppsSchemaDigest {
		t.Fatalf("schema digest = %s, want pinned %s; a deliberate shape change must bump the write version and re-pin", got, addedAppsSchemaDigest)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
