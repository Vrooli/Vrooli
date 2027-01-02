package runtimeapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/projectapi"
	"github.com/vrooli/vrooli/internal/rebaselineprogress"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestTheProgramFromBeforeTheCopyGoesBack(t *testing.T) {
	kept := t.TempDir()
	for _, name := range []string{"20261201T100000Z-a", "20261224T100000Z-b", "20261230T100000Z-c", "20261225T000000Z-empty", "attempts"} {
		if err := os.MkdirAll(filepath.Join(kept, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if name == "attempts" || name == "20261225T000000Z-empty" {
			continue
		}
		if err := os.WriteFile(filepath.Join(kept, name, "vrooli"), []byte(name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	copied := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	if got, _, err := keptBefore(kept, copied); err != nil || filepath.Base(filepath.Dir(got)) != "20261224T100000Z-b" {
		t.Errorf("program %q, %v", got, err)
	}
	if got, _, err := keptBefore(kept, copied.AddDate(0, -2, 0)); err == nil {
		t.Errorf("nothing was kept before then, and it chose %q", got)
	}
}

func TestOnlyTheInstalledVrooliGoesBack(t *testing.T) {
	plan := GoBackPlan{ownsHome: func() (bool, error) { return false, nil }}
	if err := plan.GoBack(t.Context(), t.TempDir(), t.TempDir(), nil); !errors.Is(err, operatorstate.ErrNotInstalled) || !errors.Is(plan.Allowed(), operatorstate.ErrNotInstalled) {
		t.Errorf("err = %v", err)
	}
}

// The older vrooli takes the API from the build folder before the installed one,
// and a newer API would upgrade the registry again.
func TestTheAPIGoesBackWithTheVrooli(t *testing.T) {
	for _, wasKept := range []bool{true, false} {
		kept, bin, root := t.TempDir(), t.TempDir(), t.TempDir()
		build := filepath.Join(root, ".vrooli", "build")
		if err := os.MkdirAll(build, 0o755); err != nil {
			t.Fatal(err)
		}
		write := func(path, content string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		places := []string{filepath.Join(bin, "vrooli-api"), filepath.Join(build, "vrooli-api")}
		for _, place := range places {
			write(place, "newer")
		}
		if wasKept {
			write(filepath.Join(kept, "vrooli-api"), "older")
		}
		plan := GoBackPlan{Program: filepath.Join(kept, "vrooli"), Installed: filepath.Join(bin, "vrooli")}
		place, err := plan.readyAPI(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, api := range places {
			if now, _ := os.ReadFile(api); string(now) != "newer" {
				t.Errorf("%s changed before the records did: %q", api, now)
			}
		}
		if err := place(); err != nil {
			t.Fatal(err)
		}
		for _, api := range places {
			now, err := os.ReadFile(api)
			if wasKept && string(now) != "older" || !wasKept && !errors.Is(err, os.ErrNotExist) {
				t.Errorf("kept %v: %s is %q, %v", wasKept, api, now, err)
			}
		}
	}
}

// The whole way back on a made-up home: record, vrooli and API are the older
// ones together, and the newer record is kept.
func TestTheWholeWayBack(t *testing.T) {
	for name, tc := range map[string]struct {
		unfinished bool
		// copiedAgo and keptAgo are when the record was upgraded and when the
		// last install kept the program from before.
		copiedAgo, keptAgo time.Duration
		recordBack         bool
	}{
		"after an upgrade":                       {copiedAgo: time.Hour, keptAgo: 61 * time.Minute, recordBack: true},
		"unfinished, record upgraded":            {unfinished: true, copiedAgo: time.Hour, keptAgo: 61 * time.Minute, recordBack: true},
		"unfinished, record as it was":           {unfinished: true, keptAgo: time.Hour},
		"unfinished, upgraded by an earlier one": {unfinished: true, copiedAgo: 48 * time.Hour, keptAgo: time.Hour},
	} {
		t.Run(name, func(t *testing.T) { wholeWayBack(t, tc.unfinished, tc.copiedAgo, tc.keptAgo, tc.recordBack) })
	}
}

func wholeWayBack(t *testing.T, unfinished bool, copiedAgo, keptAgo time.Duration, recordBack bool) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", "")
	testkitgo.WriteRepoContract(t, root, "scenarios")
	record, err := scenarioruntime.DefaultDBPath(home)
	if err != nil {
		t.Fatal(err)
	}
	store, err := scenarioruntime.NewSQLiteStore(t.Context(), scenarioruntime.Config{DBPath: record})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	older := scenarioruntime.SchemaVersion - 1
	copied := time.Now().UTC().Add(-copiedAgo)
	aside := fmt.Sprintf("%s.before-upgrade-%s-v%d", record, copied.Format("20060102T150405.000000000Z"), older)
	if err := scenarioruntime.SnapshotDatabase(t.Context(), record, aside); err != nil {
		t.Fatal(err)
	}
	version := func(set string) (now int) {
		t.Helper()
		path := record
		if set != "" {
			path = aside
		}
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if set != "" {
			if _, err := db.Exec("PRAGMA user_version = " + set); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.QueryRow("PRAGMA user_version").Scan(&now); err != nil {
			t.Fatal(err)
		}
		return now
	}
	version(strconv.Itoa(older))
	if copiedAgo == 0 {
		if err := os.Remove(aside); err != nil {
			t.Fatal(err)
		}
	}
	runtimeHome := filepath.Dir(filepath.Dir(record))
	kept := filepath.Join(runtimeHome, "state", "root-rebaseline", time.Now().UTC().Add(-keptAgo).Format(keptTime)+"-a")
	bin := filepath.Join(runtimeHome, "bin")
	for path, text := range map[string]string{
		filepath.Join(kept, "vrooli"): "older", filepath.Join(kept, "vrooli-api"): "older API",
		filepath.Join(bin, "vrooli"): "newer", filepath.Join(bin, "vrooli-api"): "newer API", projectapi.Built(root): "newer API",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	digest := strings.Repeat("a", 64)
	progress := filepath.Join(filepath.Dir(kept), "progress.json")
	bundle, err := cliinstall.RebaselineBundlePath(home, digest)
	if err != nil {
		t.Fatal(err)
	}
	if unfinished {
		if err := os.MkdirAll(bundle, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := rebaselineprogress.Write(progress, newPreparedRebaselineProgress(digest, digest, digest, root)); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := PlanGoBack(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	plan.ownsHome = func() (bool, error) { return true, nil }
	plan.undoMove = func(context.Context, string, string) (operatorstate.UndoneMove, error) {
		return operatorstate.UndoneMove{}, operatorstate.ErrModesNotMoved
	}
	var said strings.Builder
	plan.Describe(&said)
	if strings.Contains(said.String(), "Nothing is lost") == recordBack {
		t.Errorf("it says:\n%s", said.String())
	}
	if err := plan.GoBack(t.Context(), root, home, &said); err != nil {
		t.Fatalf("%v\n%s", err, said.String())
	}
	wantRecord, wantAside := scenarioruntime.SchemaVersion, 0
	if recordBack {
		wantRecord, wantAside = older, 1
	}
	if now := version(""); now != wantRecord {
		t.Errorf("the record is at version %d, want %d", now, wantRecord)
	}
	if left, err := rebaselineprogress.Read(progress); err != nil || preparedProgressIncomplete(left) {
		t.Errorf("the next install would go on with this one: %+v, %v", left, err)
	}
	if _, err := os.Stat(bundle); unfinished && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its bundle stays: %v", err)
	}
	if unfinished {
		// Rollback leaves automatic updates paused, but discards the failed
		// transition. A later refusal must not tell the user to resume it.
		f := newRebaselineFixture(t)
		f.enrolled, f.paused = false, true
		message := f.effects().enrollmentState(home, progress)
		if !strings.Contains(message, "paused") || strings.Contains(message, "unfinished") || strings.Contains(message, "resume") {
			t.Errorf("status after discarding the failed bundle: %s", message)
		}
	}
	for path, want := range map[string]string{filepath.Join(bin, "vrooli"): "older", filepath.Join(bin, "vrooli-api"): "older API", projectapi.Built(root): "older API"} {
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("%s is %q, want %q", path, got, want)
		}
	}
	if newer, _ := filepath.Glob(record + ".set-aside-*"); len(newer) != wantAside {
		t.Errorf("the newer record was not kept: %v", newer)
	}
}

func TestAnInstallThatReplacedNothingHasNoWayBack(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	older, newer, same := write("kept", "older"), write("newer", "newer"), write("same", "older")
	if err := differs(t.Context(), older, newer); err != nil {
		t.Error(err)
	}
	if err := differs(t.Context(), older, same); err == nil {
		t.Error("there is nothing to go back to")
	}
}
