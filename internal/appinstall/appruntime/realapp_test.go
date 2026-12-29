package appruntime_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/appinstall/appruntime"
	"github.com/vrooli/vrooli/internal/apppackage"
	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/nodejsruntime"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

// This is the whole way of one real app, with the real command: added, opened,
// updated, broken, returned, changed, kept through a Vrooli update, and removed.
// It has a home and a Vrooli folder of its own and a throwaway key.
//
//	HOME=<empty folder> VROOLI_HOME=<empty folder>/.vrooli vrooli scenario package <app> --stage <folder>
//	VROOLI_REAL_APP_STAGE=<folder> VROOLI_REAL_APP_BINARY=<vrooli> go test -run RealApp ./internal/appinstall/appruntime
const (
	stageEnv  = "VROOLI_REAL_APP_STAGE"
	binaryEnv = "VROOLI_REAL_APP_BINARY"
)

type realApp struct {
	t      *testing.T
	stage  string
	binary string
	home   string
	root   string
	site   *releasetest.Site
	entry  component.Entry
	// artifacts is "1" for a Vrooli that came as a release.
	artifacts string
}

// vrooliFolder is this repository without any app, trusting only key.
func vrooliFolder(t *testing.T, key releasetest.Key) string {
	t.Helper()
	root := t.TempDir()
	fillVrooliFolder(t, key, root)
	return root
}

func fillVrooliFolder(t *testing.T, key releasetest.Key, root string) {
	t.Helper()
	must(t, apppackage.EmptyVrooli(repocontracttest.ProjectRoot(t), root))
	must(t, os.WriteFile(filepath.Join(root, "install", "vrooli-release.pub"), key.PublicPEM, 0o644))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (r *realApp) env() []string {
	private, err := apppackage.PrivateEnv(r.home, r.root)
	must(r.t, err)
	environment := append(private, "VROOLI_APPS_SITE="+r.site.URL, buildinfo.ArtifactModeEnvVar+"="+r.artifacts)
	// The app's command, which a release builds here, uses the shared cache.
	for _, name := range []string{"GOPATH", "GOMODCACHE", "GOCACHE", "GOCACHEPROG"} {
		if value := os.Getenv(name); value != "" {
			environment = append(environment, name+"="+value)
		}
	}
	return environment
}

func (r *realApp) vrooli(args ...string) string {
	r.t.Helper()
	command := exec.Command(r.binary, args...)
	command.Env, command.Dir = r.env(), r.root
	var complaint strings.Builder
	command.Stderr = &complaint
	output, err := command.Output()
	if err != nil {
		r.t.Fatalf("vrooli %s: %v\n%s\n%s\n%s", strings.Join(args, " "), err, output, complaint.String(), r.logs())
	}
	if strings.Contains(complaint.String(), "has no terminal command yet") {
		r.t.Logf("vrooli %s: memory was short, so the app runs without its command", strings.Join(args, " "))
	}
	return string(output)
}

// logs are the ends of everything that was written down in this home.
func (r *realApp) logs() string {
	var all strings.Builder
	_ = filepath.WalkDir(filepath.Join(r.home, ".vrooli"), func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".log") {
			return nil
		}
		if text, err := os.ReadFile(path); err == nil {
			fmt.Fprintf(&all, "--- %s\n%s\n", path, text[max(0, len(text)-4000):])
		}
		return nil
	})
	return all.String()
}

// offer publishes the packaged app as it is on a day, after a change to it.
func (r *realApp) offer(day int, change func(tree string)) component.Entry {
	r.t.Helper()
	tree := filepath.Join(r.t.TempDir(), "tree")
	must(r.t, r.entry.Unpack(context.Background(), filepath.Join(r.stage, apppackage.ArchiveFile), tree))
	must(r.t, os.Remove(filepath.Join(tree, ".vrooli", "app-package.json")))
	change(tree)
	return r.site.Offer(tree, component.Entry{Version: r.entry.Version, Publisher: r.entry.Publisher, OS: r.entry.OS, Arch: r.entry.Arch,
		ReleasedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)}).Entry
}

func (r *realApp) operator() appinstall.CLI {
	return appinstall.CLI{Binary: r.binary, Env: r.env()}
}

// installer is what the command uses inside, for this test's own home.
func (r *realApp) installer() *appinstall.Apps {
	r.t.Helper()
	for _, entry := range r.env() {
		name, value, _ := strings.Cut(entry, "=")
		r.t.Setenv(name, value)
	}
	runner, err := lifecycle.NewRunner(r.root, r.home, io.Discard, io.Discard)
	must(r.t, err)
	apps, err := appinstall.Open(appinstall.Options{Root: r.root, Home: r.home, Site: r.site.URL, Runtime: appruntime.New(r.root, r.home, stopsByCommand{runner, r})})
	must(r.t, err)
	return apps
}

// stopsByCommand stops an app with the command that started it, in this test's
// own home. The test itself may not stop what it did not start.
type stopsByCommand struct {
	appruntime.Runner
	r *realApp
}

func (s stopsByCommand) StopContext(_ context.Context, name string, _ lifecycle.StopOptions) error {
	s.r.vrooli("scenario", "stop", name)
	return nil
}

func (r *realApp) do(action appinstall.Action) appinstall.Outcome {
	r.t.Helper()
	return r.grant(appinstall.Wish{Action: action})
}

func (r *realApp) grant(wish appinstall.Wish) appinstall.Outcome {
	r.t.Helper()
	ctx := context.Background()
	wish.App = r.entry.ID
	_, err := r.operator().Refresh(ctx)
	must(r.t, err)
	plan, err := r.operator().Plan(ctx, wish)
	must(r.t, err)
	if plan.Blocked != "" {
		r.t.Fatalf("%s is blocked: %s", wish.Action, plan.Blocked)
	}
	r.t.Logf("%s: %s", wish.Action, strings.Join(plan.Sentences, " "))
	var steps []string
	started := time.Now()
	note := func(p appinstall.Progress) { steps = append(steps, string(p.Step)) }
	outcome, err := r.operator().Apply(ctx, wish, plan.Digest, note)
	if plan.NeedsPerson && errors.Is(err, appinstall.ErrNeedsPerson) {
		// An agent runs this test, and the command rightly refuses it. What a
		// person would get is tried without the command.
		outcome, err = r.installer().Apply(ctx, wish, plan.Digest, note)
	}
	must(r.t, err)
	r.t.Logf("%s: %s (%s; %.1f s)", wish.Action, outcome.Sentence+" "+outcome.Detail, strings.Join(steps, ", "), time.Since(started).Seconds())
	return outcome
}

func (r *realApp) library() appinstall.Library {
	r.t.Helper()
	var library appinstall.Library
	must(r.t, json.Unmarshal([]byte(r.vrooli("scenario", "offers", "--json")), &library))
	return library
}

func (r *realApp) keptData() []appinstall.DataCopy {
	r.t.Helper()
	return r.library().KeptData[r.entry.ID]
}

func (r *realApp) look() appinstall.App {
	r.t.Helper()
	for _, app := range r.library().Apps {
		if app.ID == r.entry.ID {
			return app
		}
	}
	return appinstall.App{}
}

// isListed looks where every list of apps comes from. The list command itself
// asks the person's own Vrooli service, which knows nothing of this home.
func (r *realApp) isListed() {
	r.t.Helper()
	report, err := orchestrator.New(r.root, r.home, io.Discard, io.Discard).InventoryReport()
	must(r.t, err)
	for _, item := range report.Items {
		if item.Scenario.Slug == r.entry.ID {
			if item.Scenario.Origin != repocontract.AppAdded || item.Details.Status != scenarioruntime.StatusRunning {
				r.t.Fatalf("the added app is listed as %s and %s", item.Scenario.Origin, item.Details.Status)
			}
			return
		}
	}
	r.t.Fatalf("the added app is not in the list of apps: %+v", report)
}

// answer asks the running app itself, over the network, for its page.
func (r *realApp) answer() string {
	r.t.Helper()
	port := ""
	for _, name := range []string{"UI_PORT", "API_PORT"} {
		command := exec.Command(r.binary, "scenario", "port", r.entry.ID, name)
		command.Env, command.Dir = r.env(), r.root
		if output, err := command.Output(); err == nil {
			port = strings.TrimSpace(string(output))
			break
		}
	}
	client := http.Client{Timeout: 5 * time.Second}
	response, err := client.Get("http://127.0.0.1:" + port + "/")
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	must(r.t, err)
	return string(body)
}

func says(word string) func(string, *testing.T) {
	return func(tree string, t *testing.T) {
		t.Helper()
		page := filepath.Join(tree, "ui", "dist", "index.html")
		data, err := os.ReadFile(page)
		must(t, err)
		must(t, os.WriteFile(page, []byte(strings.Replace(string(data), "</head>", fmt.Sprintf("<meta name=\"release\" content=%q></head>", word), 1)), 0o644))
	}
}

func (r *realApp) storage(name string) string {
	return filepath.Join(r.home, ".vrooli", "data", "vrooli", r.entry.ID, name)
}

// database runs SQL on the app's own database file.
func (r *realApp) database(sql string) string {
	r.t.Helper()
	output, err := exec.Command("sqlite3", r.storage(r.entry.ID+".db"), ".timeout 5000", sql).CombinedOutput()
	if err != nil {
		r.t.Fatalf("%s: %v: %s", sql, err, output)
	}
	return strings.TrimSpace(string(output))
}

// changesTheDatabase makes a release that runs sql before its program does
// anything, as a release with a new form for its data would.
func (r *realApp) changesTheDatabase(tree, sql, then string) {
	r.t.Helper()
	program := filepath.Join(tree, "api", r.entry.ID+"-api")
	must(r.t, os.Rename(program, program+"-itself"))
	script := fmt.Sprintf("#!/bin/sh\nsqlite3 \"$SCENARIO_DATA_DIR/%s.db\" '.timeout 5000' %q || exit 9\n%s\n", r.entry.ID, sql, then)
	must(r.t, os.WriteFile(program, []byte(script), 0o755))
}

func newRealApp(t *testing.T) (*realApp, releasetest.Key) {
	t.Helper()
	stage, binary := os.Getenv(stageEnv), os.Getenv(binaryEnv)
	if stage == "" || binary == "" {
		t.Skipf("set %s and %s to run one real app through its whole life", stageEnv, binaryEnv)
	}
	key := releasetest.NewKey(t)
	r := &realApp{t: t, stage: stage, binary: binary, home: t.TempDir(), root: vrooliFolder(t, key), site: releasetest.NewSite(t, key)}
	// Vrooli's own Node of whoever runs this, when there is one. Otherwise the
	// first app fetches it, which needs the internet.
	node, err := nodejsruntime.PinnedVersion()
	must(t, err)
	own, err := os.UserHomeDir()
	must(t, err)
	if lender := (nodejsruntime.RuntimeManager{Home: own}); lender.Has(t.Context(), node) {
		_, err := lender.Lend(t.Context(), node, r.home)
		must(t, err)
	}
	// What this test looks up in its own process must not see the person's home
	// either.
	t.Setenv("HOME", r.home)
	t.Setenv("VROOLI_HOME", filepath.Join(r.home, ".vrooli"))
	data, err := os.ReadFile(filepath.Join(stage, apppackage.EntryFile))
	must(t, err)
	must(t, json.Unmarshal(data, &r.entry))
	t.Cleanup(func() {
		command := exec.Command(binary, "scenario", "stop", r.entry.ID)
		command.Env, command.Dir = r.env(), r.root
		_ = command.Run()
	})
	return r, key
}

// The real Node for a real app, fetched into an empty home as an install does it.
// No app starts here, so this may have the internet:
//
//	VROOLI_REAL_NODE=1 VROOLI_REAL_APP_STAGE=<folder> go test -run RealNode ./internal/appinstall/appruntime
func TestRealNodeComesForARealApp(t *testing.T) {
	stage, home := os.Getenv(stageEnv), t.TempDir()
	if os.Getenv("VROOLI_REAL_NODE") == "" || stage == "" {
		t.Skipf("set VROOLI_REAL_NODE and %s to fetch Node for one real app", stageEnv)
	}
	var entry component.Entry
	data, err := os.ReadFile(filepath.Join(stage, apppackage.EntryFile))
	must(t, err)
	must(t, json.Unmarshal(data, &entry))
	key := releasetest.NewKey(t)
	installs := appruntime.New(vrooliFolder(t, key), home, nil)
	needs, err := installs.Missing(t.Context(), entry.Manifest)
	if err != nil || len(needs) != 1 || needs[0].Name != "Node" || needs[0].Bytes == 0 || !needs[0].Brought {
		t.Fatalf("an empty home needs %+v, %v", needs, err)
	}
	started := time.Now()
	must(t, installs.Provide(t.Context(), entry.Manifest, needs))
	t.Logf("fetched in %.1f s", time.Since(started).Seconds())
	if needs, err := installs.Missing(t.Context(), entry.Manifest); err != nil || len(needs) != 0 {
		t.Fatalf("Node was fetched and is still lacking: %+v, %v", needs, err)
	}
}

func TestRealApp(t *testing.T) {
	r, key := newRealApp(t)
	id := r.entry.ID

	r.offer(1, func(tree string) { says("first")(tree, t) })
	r.do(appinstall.ActionAdd)
	if !strings.Contains(r.answer(), `content="first"`) {
		t.Fatal("the added app does not answer with its page")
	}
	r.isListed()
	r.database("CREATE TABLE mine (word TEXT); INSERT INTO mine VALUES ('first')")
	must(t, os.WriteFile(r.storage("note"), []byte("mine"), 0o600))
	if changed := r.look().ChangedFiles; len(changed) != 0 {
		t.Fatalf("running the app changed its own files: %v", changed)
	}

	r.offer(2, func(tree string) {
		says("second")(tree, t)
		r.changesTheDatabase(tree, "UPDATE mine SET word = 'changed by the second' WHERE word = 'first'", `exec "$0-itself" "$@"`)
	})
	r.do(appinstall.ActionUpdate)
	if word := r.database("SELECT word FROM mine"); !strings.Contains(r.answer(), `content="second"`) || word != "changed by the second" {
		t.Fatalf("the update does not answer, or did not change the database: %q", word)
	}
	r.database("INSERT INTO mine VALUES ('made with the second')")

	r.offer(3, func(tree string) {
		says("third")(tree, t)
		r.changesTheDatabase(tree, "DROP TABLE mine", "exit 1")
	})
	if outcome := r.do(appinstall.ActionUpdate); !outcome.Returned {
		t.Fatalf("a broken update was accepted: %+v", outcome)
	}
	if words := r.database("SELECT group_concat(word, ', ') FROM mine"); !strings.Contains(r.answer(), `content="second"`) || words != "changed by the second, made with the second" {
		t.Fatalf("the one from before is not back as it was: %q", words)
	}
	if ok := r.database("PRAGMA integrity_check"); ok != "ok" {
		t.Fatalf("the database is damaged: %s", ok)
	}

	// These save what they are given and are never well: one takes requests, and
	// of the other only the page still does when its engine has died.
	for i, then := range []string{`exec python3 -m http.server --bind 127.0.0.1 "$API_PORT"`, "sleep 4; exit 1"} {
		r.offer(4+i, func(tree string) {
			r.changesTheDatabase(tree, "INSERT INTO mine VALUES ('typed into it')", then)
		})
		if outcome := r.do(appinstall.ActionUpdate); !outcome.Returned || !strings.Contains(outcome.Sentence, "is kept until you delete it") {
			t.Fatalf("%q: outcome = %+v", then, outcome)
		}
		if words := r.database("SELECT group_concat(word, ', ') FROM mine"); !strings.Contains(r.answer(), `content="second"`) || words != "changed by the second, made with the second" {
			t.Fatalf("the one from before is not back as it was: %q", words)
		}
		typed := r.keptData()
		if len(typed) == 0 || typed[0].Why != appdata.WhyTried {
			t.Fatalf("what was typed is not kept: %+v", typed)
		}
		if words, err := exec.Command("sqlite3", filepath.Join(typed[0].Folder, "data", id+".db"), "SELECT word FROM mine").CombinedOutput(); err != nil || !strings.Contains(string(words), "typed into it") {
			t.Fatalf("the copy says %q, %v", words, err)
		}
		if plan, err := r.operator().Plan(t.Context(), appinstall.Wish{Action: appinstall.ActionUpdate, App: id}); err != nil || plan.Allow != appinstall.AllowTryAgain {
			t.Fatalf("it would be tried again by itself: %+v, %v", plan, err)
		}
		t.Logf("copies of a person's: %+v", typed)
		for _, copy := range typed {
			r.grant(appinstall.Wish{Action: appinstall.ActionRemove, DeleteCopy: copy.ID})
		}
	}

	// A person goes back: newer data stays, and the older copy is on offer.
	plan, err := r.operator().Plan(t.Context(), appinstall.Wish{Action: appinstall.ActionGoBack, App: id})
	must(t, err)
	if plan.Data == nil || len(plan.Data.Copies) != 1 {
		t.Fatalf("no copy is on offer: %+v", plan)
	}
	r.do(appinstall.ActionGoBack)
	if words := r.database("SELECT count(*) FROM mine"); !strings.Contains(r.answer(), `content="first"`) || words != "2" {
		t.Fatalf("going back did not bring the first one with the newer data: %q", words)
	}
	r.grant(appinstall.Wish{Action: appinstall.ActionGoBack, DataCopy: plan.Data.Copies[0].ID})
	if words := r.database("SELECT group_concat(word) FROM mine"); !strings.Contains(r.answer(), `content="first"`) || words != "first" {
		t.Fatalf("the older copy is not back: %q", words)
	}
	if kept := r.keptData(); len(kept) != 1 || kept[0].Bytes == 0 {
		t.Fatalf("what was made since is not kept: %+v", kept)
	}

	// The person changes the app, takes the new one, and returns to their own.
	changed := filepath.Join(r.home, ".vrooli", "apps", id, r.look().Installed.ID, "ui", "dist", "index.html")
	page, err := os.ReadFile(changed)
	must(t, err)
	must(t, os.WriteFile(changed, []byte(strings.Replace(string(page), `content="first"`, `content="my own"`, 1)), 0o644))
	r.offer(6, func(tree string) { says("sixth")(tree, t) })
	r.grant(appinstall.Wish{Action: appinstall.ActionUpdate, SetMineAside: true})
	mine := r.look().SetAside
	if !strings.Contains(r.answer(), `content="sixth"`) || len(mine) != 1 || mine[0].ChangedFileCount != 1 {
		t.Fatalf("set aside = %+v", mine)
	}
	r.grant(appinstall.Wish{Action: appinstall.ActionGoBack, Release: mine[0].ID})
	if !strings.Contains(r.answer(), `content="my own"`) {
		t.Fatal("the changed copy is not back")
	}

	// A Vrooli update is a new folder with nothing of the old one in it.
	r.vrooli("scenario", "stop", id)
	r.root = vrooliFolder(t, key)
	r.vrooli("scenario", "start", id)
	if !strings.Contains(r.answer(), `content="my own"`) {
		t.Fatal("the app did not survive a Vrooli update")
	}
	r.isListed()
	if note, err := os.ReadFile(r.storage("note")); err != nil || string(note) != "mine" {
		t.Fatalf("data was lost: %v", err)
	}

	if kept := r.keptData(); len(kept) != 1 {
		t.Fatalf("what was made since did not last through the update: %+v", kept)
	}
	r.do(appinstall.ActionRemove)
	if kept := r.keptData(); len(kept) != 1 {
		t.Fatalf("removing the app took a copy that is a person's: %+v", kept)
	}
	if r.look().Origin != "" || r.answer() != "" {
		t.Fatal("the app is still there")
	}
	if _, err := os.Stat(r.storage("note")); err != nil {
		t.Fatal("removing the app deleted what was made with it")
	}
}

// An app that comes with Vrooli keeps its data through Vrooli's own updates,
// also through the first one after releases that kept it in their own folder.
func TestRealAppKeepsItsDataThroughVrooliReleases(t *testing.T) {
	r, key := newRealApp(t)
	id := r.entry.ID
	release := func(name string, receipt releaseinstall.Receipt) {
		r.root = repocontract.SourceRootInCache(r.home, name)
		fillVrooliFolder(t, key, r.root)
		app := filepath.Join(r.root, "scenarios", id)
		must(t, r.entry.Unpack(t.Context(), filepath.Join(r.stage, apppackage.ArchiveFile), app))
		must(t, os.Remove(filepath.Join(app, ".vrooli", "app-package.json")))
		// A Vrooli release has the source of the app's command, not the command.
		must(t, os.RemoveAll(filepath.Join(app, "cli")))
		must(t, os.CopyFS(filepath.Join(app, "cli"), os.DirFS(filepath.Join(repocontracttest.ProjectRoot(t), "scenarios", id, "cli"))))
		receipt.SchemaVersion, receipt.Version, receipt.SourceRoot = releaseinstall.ReceiptSchemaVersion, name, r.root
		data, err := json.Marshal(receipt)
		must(t, err)
		must(t, os.WriteFile(releaseinstall.ReceiptPath(r.home), data, 0o644))
	}
	r.artifacts = "1"
	old := repocontract.SourceRootInCache(r.home, "1.0.0")
	left := filepath.Join(old, "scenarios", id, "data")
	must(t, os.MkdirAll(left, 0o755))
	if output, err := exec.Command("sqlite3", filepath.Join(left, id+".db"), "CREATE TABLE mine (word TEXT); INSERT INTO mine VALUES ('years of work')").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}

	release("2.0.0", releaseinstall.Receipt{DataOutside: true, DataLeftIn: old})
	r.vrooli("scenario", "start", id)
	if words := r.database("SELECT word FROM mine"); words != "years of work" {
		t.Fatalf("after the first update: %q", words)
	}
	r.database("INSERT INTO mine VALUES ('more')")
	r.vrooli("scenario", "stop", id)

	release("3.0.0", releaseinstall.Receipt{DataOutside: true, DataLeftIn: old})
	r.vrooli("scenario", "start", id)
	if words := r.database("SELECT group_concat(word) FROM mine"); words != "years of work,more" || r.answer() == "" {
		t.Fatalf("after the second update: %q", words)
	}
	if _, err := os.Stat(filepath.Join(r.root, "scenarios", id, "data")); !os.IsNotExist(err) {
		t.Fatalf("the app still writes in the release folder: %v", err)
	}
}
