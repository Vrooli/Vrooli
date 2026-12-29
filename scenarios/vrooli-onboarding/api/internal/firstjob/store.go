package firstjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// State is where a run is, for a person.
type State string

const (
	Working   State = "working"
	Ready     State = "ready"
	Kept      State = "kept"
	Discarded State = "discarded"
	Undone    State = "undone"
	Failed    State = "failed"
	Stopped   State = "stopped"
)

// Stage is what is being done while a run works. A run that was cut off goes on
// from here.
type Stage string

const (
	stageCheck Stage = "check"
	stageFix   Stage = "fix"
	stageProve Stage = "prove"
)

// Line is one line of the work, in plain words.
type Line struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Run is one job that was started.
type Run struct {
	ID         string            `json:"id"`
	Key        string            `json:"key"`
	Job        string            `json:"job"`
	Choices    map[string]string `json:"choices"`
	Role       string            `json:"role,omitempty"`
	CostsExtra bool              `json:"costs_extra,omitempty"`
	State      State             `json:"state"`
	Stage      Stage             `json:"stage"`
	Lines      []Line            `json:"lines,omitempty"`
	Before     *Checks           `json:"before,omitempty"`
	After      *Checks           `json:"after,omitempty"`
	// Told is the end of what the tests printed before, for the agent.
	Told      string `json:"told,omitempty"`
	AgentTask string `json:"agent_task,omitempty"`
	AgentRun  string `json:"agent_run,omitempty"`
	// ReadTo is how far the agent's acts were read.
	ReadTo      int64     `json:"read_to,omitempty"`
	Copy        string    `json:"copy,omitempty"`
	Files       []File    `json:"files,omitempty"`
	PatchSHA256 string    `json:"patch_sha256,omitempty"`
	Summary     string    `json:"summary,omitempty"`
	Error       string    `json:"error,omitempty"`
	Next        string    `json:"next,omitempty"`
	StartedAt   time.Time `json:"started_at"`
	FinishedAt  time.Time `json:"finished_at,omitzero"`
}

const maxLines = 200

// say adds a line. The same line twice in a row is said once.
func (r *Run) say(at time.Time, text string) {
	if last := len(r.Lines) - 1; last >= 0 && r.Lines[last].Text == text {
		return
	}
	r.Lines = append(r.Lines, Line{Text: text, At: at})
	if len(r.Lines) > maxLines {
		r.Lines = slices.Delete(r.Lines, 1, 1+len(r.Lines)-maxLines)
	}
}

func (r *Run) end(state State, at time.Time) {
	r.State, r.Stage, r.FinishedAt, r.Told = state, "", at, ""
}

// Store keeps runs as one file each.
type Store struct {
	Dir func(ctx context.Context) (string, error)
}

const folderName = "first-jobs"

var runID = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[0-9a-f]{12}$`)

func (s *Store) folder() (string, error) {
	dir, err := s.Dir(context.Background())
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, folderName), nil
}

// Load reads one run.
func (s *Store) Load(id string) (Run, error) {
	if !runID.MatchString(id) {
		return Run{}, ErrNoRun
	}
	dir, err := s.folder()
	if err != nil {
		return Run{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return Run{}, ErrNoRun
	}
	if err != nil {
		return Run{}, err
	}
	var run Run
	if err := json.Unmarshal(data, &run); err != nil {
		return Run{}, fmt.Errorf("read run %s: %w", id, err)
	}
	if run.ID != id {
		return Run{}, fmt.Errorf("the saved job does not match %s", id)
	}
	return run, nil
}

// Save writes one run in one step, so a reader never sees half of it.
func (s *Store) Save(run Run) error {
	if !runID.MatchString(run.ID) {
		return ErrNoRun
	}
	dir, err := s.folder()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(run)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".run-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, run.ID+".json"))
}

// recentRuns is how many runs are looked through. Older ones are history.
const recentRuns = 200

// List reads the newest runs, newest first.
func (s *Store) List() ([]Run, error) {
	dir, err := s.folder()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, entry := range slices.Backward(entries) {
		id, isRun := strings.CutSuffix(entry.Name(), ".json")
		if !isRun || !runID.MatchString(id) {
			continue
		}
		run, err := s.Load(id)
		if err != nil {
			continue // One broken file does not hide the others.
		}
		if runs = append(runs, run); len(runs) == recentRuns {
			break
		}
	}
	return runs, nil
}
