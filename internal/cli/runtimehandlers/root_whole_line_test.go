package runtimehandlers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	platform "github.com/vrooli/platform-go"
	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/rebaselineprogress"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/updatelog"
)

// rehearsal writes down what a run does, in order, with a stand-in for
// everything outside this package.
type rehearsal struct {
	did          []string
	fail         string // the step that doesn't work
	helper       *fakeHelper
	tasks        []runtimeapp.OpenTask
	queue        error                        // why the queue can't be read
	plannedAfter int                          // how much was done when it last looked at what to go back to
	begun        *rebaselineprogress.Progress // the install that was not finished
}

func (r *rehearsal) step(name string) error {
	r.did = append(r.did, name)
	if r.fail == name {
		return errors.New(name + " doesn't work")
	}
	return nil
}

func rehearse(t *testing.T, fail string) *rehearsal {
	t.Helper()
	r := &rehearsal{fail: fail, helper: &fakeHelper{old: true}}
	if fail == "password" {
		r.helper.problem = errors.New("no password")
	}
	withCaller(t, cliutil.CallerKindUnknown, operatorPaneCgroup)
	oldHelper, oldRun, oldPlan, oldMay, oldBack, oldRuns, oldUnused, oldWait, oldService, oldAPI := helperOf, runInstalled, planGoBack, mayGoBack, goBackNow, whatRuns, unusedNow, unusedWait, service, apiOf
	t.Cleanup(func() {
		helperOf, runInstalled, planGoBack, mayGoBack, goBackNow, whatRuns, unusedNow, unusedWait, service, apiOf = oldHelper, oldRun, oldPlan, oldMay, oldBack, oldRuns, oldUnused, oldWait, oldService, oldAPI
	})
	helperOf = func(string, string, io.Writer) helperRenewal { return r.helper }
	runInstalled = func(_ context.Context, _, _ string, _ io.Reader, out, _ io.Writer, args ...string) error {
		_, _ = io.WriteString(out, "said by "+args[0]+"\n")
		return r.step(strings.Join(args, " "))
	}
	planGoBack = func(context.Context, string) (runtimeapp.GoBackPlan, error) {
		r.plannedAfter = len(r.did)
		return runtimeapp.GoBackPlan{Program: "/kept/vrooli", Installed: "/bin/vrooli", Unfinished: r.begun}, nil
	}
	mayGoBack = func(runtimeapp.GoBackPlan) error {
		if r.fail == "another program" {
			return errors.New("only the installed vrooli")
		}
		return nil
	}
	whatRuns = func(context.Context, string, string) (controlplane.WhatRuns, error) {
		if r.fail == "what runs" {
			return controlplane.WhatRuns{}, errors.New("what runs is unreadable")
		}
		return controlplane.WhatRuns{Engines: [][]string{{"records"}}, Apps: []string{"notes"}}, nil
	}
	goBackNow = func(runtimeapp.GoBackPlan, context.Context, string, string, io.Writer) error {
		return r.step("records")
	}
	unusedNow = func(context.Context, string) error {
		if r.fail == "still open" {
			return scenarioruntime.ErrRegistryOpen
		}
		return nil
	}
	apiOf = func(string, string) (ownAPI, error) { return rehearsedAPI{r}, nil }
	oldTasks := openTasks
	t.Cleanup(func() { openTasks = oldTasks })
	openTasks = func(context.Context, string, time.Time) ([]runtimeapp.OpenTask, error) { return r.tasks, r.queue }
	unusedWait = 10 * time.Millisecond
	service = func(_ context.Context, verb string, units ...string) error {
		if verb != "is-active" {
			r.did = append(r.did, verb+" "+units[0])
		}
		return nil
	}
	return r
}

// closedWindow is a terminal that is gone.
type closedWindow struct{}

func (closedWindow) Write([]byte) (int, error) { return 0, errors.New("input/output error") }

func terminalSaying(t *testing.T, text string) *os.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "typed")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}

func lastRun(t *testing.T) string {
	t.Helper()
	run, err := updatelog.Last(os.Getenv("HOME"))
	if err != nil || run == nil || run.Result == updatelog.NotEnded {
		t.Fatalf("last run: %+v, %v", run, err)
	}
	text, err := os.ReadFile(run.Log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(text), "\n") // without its own first and last line
	return strings.Join(lines[1:len(lines)-2], "")
}

func aHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("VROOLI_HOME", "")
	t.Setenv("SUDO_USER", "")
}

func TestTheWayBack(t *testing.T) {
	autoheal, _ := platform.CoreUnitByID(platform.CoreUnitAutohealLoop)
	for name, tc := range map[string]struct {
		fail, answer string
		code         int
		went, begun  bool
		says         string
	}{
		"yes":              {answer: "yes\n", went: true, begun: true, says: "The older Vrooli runs again"},
		"no":               {answer: "no\n", says: "Nothing was changed"},
		"records fail":     {answer: "yes\n", fail: "records", code: 1, went: true, begun: true, says: "not finished"},
		"still in use":     {answer: "yes\n", fail: "still open", code: 1, begun: true, says: "not finished"},
		"a stop complains": {answer: "yes\n", fail: "stop", went: true, begun: true, says: "The older Vrooli runs again"},
		"an app stays off": {answer: "yes\n", fail: "scenario start notes", went: true, begun: true, says: "notes did not start: scenario start notes doesn't work. To see why: vrooli scenario start notes"},
		"broken record":    {answer: "yes\n", fail: "what runs", went: true, begun: true, says: "Start the rest yourself"},
		"another program":  {answer: "yes\n", fail: "another program", code: 1, says: "only the installed vrooli"},
		"no start":         {answer: "yes\n", fail: "start the API", code: 1, went: true, begun: true, says: "vrooli develop"},
	} {
		t.Run(name, func(t *testing.T) {
			aHome(t)
			r := rehearse(t, tc.fail)
			var out, problem bytes.Buffer
			code := runRootGoBack(t.Context(), nil, terminalSaying(t, tc.answer), &out, &problem, func() (string, error) { return "/root", nil })
			if code != tc.code || !strings.Contains(out.String(), tc.says) || slices.Contains(r.did, "records") != tc.went {
				t.Fatalf("code %d, did %q\n%s", code, r.did, out.String())
			}
			if !strings.Contains(out.String(), "All apps and engines stop") || out.String() != lastRun(t) {
				t.Errorf("window and file differ, or it doesn't say what ends:\n%s\n---\n%s", out.String(), lastRun(t))
			}
			if !tc.begun {
				if len(r.did) != 0 {
					t.Errorf("did %q", r.did)
				}
				return
			}
			// Nothing may start Vrooli in the middle, and all of it runs again.
			at := func(step string) int { return slices.Index(r.did, step) }
			order := []int{at("stop " + autoheal.Systemd), at("stop"), at("runtime supervisor uninstall --user"), at("stop the API"), at("runtime supervisor install --user"), at("start the API")}
			if tc.fail != "what runs" { // engines first, and Autoheal last: it would start the same ones
				order = append(order, at("resource start records"), at("scenario start notes"))
			}
			order = append(order, at("start "+autoheal.Systemd))
			if tc.went && r.plannedAfter != at("records") {
				t.Errorf("planned after %d steps of %q; stopping may upgrade the record", r.plannedAfter, r.did)
			}
			if tc.went && at("stop the API") > at("records") {
				t.Errorf("the API could still open the records: %q", r.did)
			}
			if slices.Contains(order, -1) || !slices.IsSorted(order) {
				t.Errorf("order %v of %q", order, r.did)
			}
		})
	}
}

func TestTheWayBackGoesOnWithoutItsWindow(t *testing.T) {
	aHome(t)
	r := rehearse(t, "")
	if code := runRootGoBack(t.Context(), []string{"--yes"}, terminalSaying(t, ""), closedWindow{}, closedWindow{}, func() (string, error) { return "/root", nil }); code != 0 || !slices.Contains(r.did, "start the API") {
		t.Fatalf("code %d, did %q", code, r.did)
	}
	if text := lastRun(t); !strings.Contains(text, "said by runtime") || !strings.Contains(text, "The older Vrooli runs again") {
		t.Errorf("the file says:\n%s", text)
	}
}

func TestWithoutThePasswordTheWayBackDoesNotBegin(t *testing.T) {
	aHome(t)
	r := rehearse(t, "password")
	terminal, err := os.Open(os.DevNull) // a character device, as a terminal is
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	var out bytes.Buffer
	if code := runRootGoBack(t.Context(), []string{"--yes"}, terminal, &out, &out, func() (string, error) { return "/root", nil }); code != 1 || len(r.did) != 0 || !strings.Contains(out.String(), "the way back has not begun") {
		t.Errorf("code %d, did %q: %s", code, r.did, out.String())
	}
}

func TestAFailedInstallSaysWhereItLeavesTheComputer(t *testing.T) {
	for name, tc := range map[string]struct {
		fail    string
		begun   bool
		says    []string
		silence string
	}{
		"fails before it begins": {fail: "install", says: []string{"helper is the new one", "make rebaseline"}, silence: "vrooli runtime update go-back"},
		"password refused":       {fail: "password", silence: "helper is the new one"},
		"install fails":          {fail: "install", begun: true, says: []string{"helper is the new one", "make rebaseline", "vrooli runtime update go-back"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, source := withForceSeams(t)
			checkout, _ := source()
			r := rehearse(t, tc.fail)
			if tc.begun {
				r.begun = &rebaselineprogress.Progress{}
			}
			rebaselineRootFn = func(ctx context.Context, _ string, request runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
				if _, err := request.Confirm(runtimeapp.RebaselinePlan{}); err != nil {
					return runtimeapp.RebaselineResult{}, err
				}
				if err := request.BeforeEffects(ctx, helperAdmission(t)); err != nil {
					return runtimeapp.RebaselineResult{}, err
				}
				return runtimeapp.RebaselineResult{}, errors.New("the install doesn't work")
			}
			terminal, err := os.Open(os.DevNull)
			if err != nil {
				t.Fatal(err)
			}
			defer terminal.Close()
			var out bytes.Buffer
			code := runRootRebaseline(t.Context(), []string{"runtime", "update", "rebaseline", checkout + "/candidate"}, terminal, &out, &out, source)
			text := out.String()
			if code != 1 || !strings.Contains(text, "No app, no agent and no open session ends") || !strings.Contains(text, "administrator password") {
				t.Errorf("code %d:\n%s", code, text)
			}
			for _, want := range tc.says {
				if !strings.Contains(text, want) {
					t.Errorf("doesn't say %q:\n%s", want, text)
				}
			}
			if tc.silence != "" && strings.Contains(text, tc.silence) {
				t.Errorf("says %q:\n%s", tc.silence, text)
			}
			if kept := lastRun(t); !strings.Contains(text, kept) || kept == "" {
				t.Errorf("the file says:\n%s", kept)
			}
		})
	}
}

// The API from before can't read the newer record and would go on answering, so
// the install itself puts the installed one in its place.
func TestAnInstallStartsTheInstalledAPI(t *testing.T) {
	const renew = "start the API"
	for fail, code := range map[string]int{"": 0, renew: 1, "ask the API": 1} {
		_, source := withForceSeams(t)
		checkout, _ := source()
		r := rehearse(t, fail)
		rebaselineRootFn = func(context.Context, string, runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
			_ = r.step("install")
			return runtimeapp.RebaselineResult{}, nil
		}
		terminal, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer terminal.Close()
		var out bytes.Buffer
		got := runRootRebaseline(t.Context(), []string{"runtime", "update", "rebaseline", checkout + "/candidate"}, terminal, &out, &out, source)
		want := []string{"install", renew, "ask the API"}
		if fail == renew {
			want = want[:2]
		}
		if got != code || !slices.Equal(r.did, want) {
			t.Errorf("fail %q: code %d, did %q\n%s", fail, got, r.did, out.String())
		}
		if says := strings.Contains(out.String(), "its API does not work"); says != (code == 1) {
			t.Errorf("fail %q: %s", fail, out.String())
		}
	}
}

// The older queue runs a task a second time that was running when its
// supervisor went away.
func TestNothingBeginsWhileATaskIsOpen(t *testing.T) {
	terminal, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	for name, begin := range map[string]func(*rehearsal, io.Writer) int{
		"way back": func(_ *rehearsal, out io.Writer) int {
			return runRootGoBack(t.Context(), []string{"--yes"}, terminalSaying(t, ""), out, out, func() (string, error) { return "/root", nil })
		},
		"install": func(r *rehearsal, out io.Writer) int {
			run := runInstalled
			_, source := withForceSeams(t)
			runInstalled = run
			checkout, _ := source()
			rebaselineRootFn = func(context.Context, string, runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
				return runtimeapp.RebaselineResult{}, r.step("install")
			}
			return runRootRebaseline(t.Context(), []string{"runtime", "update", "rebaseline", checkout + "/candidate"}, terminal, out, out, source)
		},
	} {
		soon := time.Now().Add(50 * time.Minute)
		for _, tc := range []struct {
			task      runtimeapp.OpenTask
			installed string // what the installed vrooli doesn't know
			says      []string
		}{
			{runtimeapp.OpenTask{ID: "t1", Owner: "notes", Running: true}, "", []string{"vrooli capacity job-cancel t1"}},
			{runtimeapp.OpenTask{ID: "t2", Owner: "notes"}, "", []string{"at any moment", "vrooli capacity job-reschedule t2 --at 4h"}},
			{runtimeapp.OpenTask{ID: "t3", Owner: "notes", NotBefore: soon}, "", []string{"after " + soon.Format("15:04")}},
			{runtimeapp.OpenTask{ID: "t1", Owner: "notes", Running: true}, "capacity job-cancel --help", []string{"vrooli capacity queue cancel t1"}},
			{runtimeapp.OpenTask{ID: "t2", Owner: "notes"}, "capacity job-cancel --help", []string{"vrooli capacity queue reschedule t2 --after 4h"}},
		} {
			aHome(t)
			r := rehearse(t, tc.installed)
			r.tasks = []runtimeapp.OpenTask{tc.task}
			var out bytes.Buffer
			if code := begin(r, &out); code != 1 || !slices.Equal(r.did, []string{"capacity job-cancel --help"}) || !strings.Contains(out.String(), "Nothing was changed") {
				t.Errorf("%s with %+v: code %d, did %q\n%s", name, tc.task, code, r.did, out.String())
			}
			for _, says := range tc.says {
				if !strings.Contains(out.String(), says) {
					t.Errorf("%s doesn't say %q:\n%s", name, says, out.String())
				}
			}
		}
	}
}

// Somebody goes back because the newer version is broken, so its queue may be
// unreadable. That needs a yes of its own and is never a dead end.
func TestAnUnreadableQueueNeedsAYesOfItsOwn(t *testing.T) {
	for name, tc := range map[string]struct {
		args  []string
		typed string
		went  bool
	}{
		"both":              {typed: "yes\nyes\n", went: true},
		"only the first":    {typed: "yes\nno\n"},
		"not this one":      {typed: "no\n"},
		"--yes is one only": {args: []string{"--yes"}},
		"both as words":     {args: []string{"--yes", tasksUnknownFlag}, went: true},
	} {
		t.Run(name, func(t *testing.T) {
			aHome(t)
			r := rehearse(t, "")
			r.queue = errors.New("file is not a database")
			var out bytes.Buffer
			runRootGoBack(t.Context(), tc.args, terminalSaying(t, tc.typed), &out, &out, func() (string, error) { return "/root", nil })
			if went := slices.Contains(r.did, "records"); went != tc.went || !strings.Contains(out.String(), "run twice") && !slices.Contains(tc.args, tasksUnknownFlag) {
				t.Errorf("went back %v, want %v; did %q\n%s", went, tc.went, r.did, out.String())
			}
		})
	}
}

// The queue would run such a task twice, side by side, so the last look comes
// after the last thing a person does, and before anything has changed.
func TestATaskThatStartsWhileSomebodyTypesIsSeen(t *testing.T) {
	terminal, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer terminal.Close()
	for name, begin := range map[string]func(io.Writer) int{
		"way back": func(out io.Writer) int {
			return runRootGoBack(t.Context(), []string{"--yes"}, terminal, out, out, func() (string, error) { return "/root", nil })
		},
		"install": func(out io.Writer) int {
			ask := openTasks
			run, helper := runInstalled, helperOf
			_, source := withForceSeams(t)
			openTasks, runInstalled, helperOf = ask, run, helper
			checkout, _ := source()
			rebaselineRootFn = func(ctx context.Context, _ string, request runtimeapp.RebaselineRequest) (runtimeapp.RebaselineResult, error) {
				return runtimeapp.RebaselineResult{}, request.BeforeEffects(ctx, helperAdmission(t))
			}
			return runRootRebaseline(t.Context(), []string{"runtime", "update", "rebaseline", checkout + "/candidate"}, terminal, out, out, source)
		},
	} {
		aHome(t)
		r := rehearse(t, "")
		openTasks = func(context.Context, string, time.Time) ([]runtimeapp.OpenTask, error) {
			if r.helper.asked == 0 {
				return nil, nil
			}
			return []runtimeapp.OpenTask{{ID: "late", Running: true}}, nil
		}
		var out bytes.Buffer
		if code := begin(&out); code != 1 || r.helper.runs != 0 || !slices.Equal(r.did, []string{"capacity job-cancel --help"}) || !strings.Contains(out.String(), "late") {
			t.Errorf("%s: code %d, helper renewed %d times, did %q\n%s", name, code, r.helper.runs, r.did, out.String())
		}
	}
}

type rehearsedAPI struct{ r *rehearsal }

func (a rehearsedAPI) Stop()                                  { _ = a.r.step("stop the API") }
func (a rehearsedAPI) Start(context.Context, io.Writer) error { return a.r.step("start the API") }
func (a rehearsedAPI) Reads(context.Context) error            { return a.r.step("ask the API") }

// An interrupted install is finished by the program it retained, whichever
// vrooli finds it.
func TestResumeLetsTheRetainedProgramLead(t *testing.T) {
	home := t.TempDir()
	candidate := filepath.Join(home, "vrooli")
	if err := os.WriteFile(candidate, []byte("#!/bin/sh\necho \"led by $0 with $*\"\nexit 7\n"), 0o700); err != nil { // #nosec G306 -- a stand-in program.
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := leadOwnInstall(t.Context(), candidate, &out, &out); code != 7 || out.String() != "led by "+candidate+" with runtime update rebaseline "+candidate+"\n" {
		t.Errorf("code %d: %s", code, out.String())
	}
	if code := leadOwnInstall(t.Context(), candidate+"-gone", &out, &out); code != 1 || !strings.Contains(out.String(), "couldn't be started") {
		t.Errorf("code %d: %s", code, out.String())
	}
}
