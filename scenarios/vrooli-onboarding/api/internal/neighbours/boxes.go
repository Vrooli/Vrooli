package neighbours

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/firstjob"
)

// Boxes keeps copies of folders to work on, in the app made for that.
type Boxes struct{ App }

// testTime is how long a person's own tests may take.
const testTime = 20 * time.Minute

type refusal struct {
	Error   string `json:"error"`
	Details struct {
		Code         string   `json:"code"`
		ChangedFiles []string `json:"changedFiles"`
	} `json:"details"`
}

func (b Boxes) call(ctx context.Context, method, path string, body, answer any) error {
	base, err := b.base(ctx)
	if err != nil {
		return err
	}
	var content io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		content = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, base+"/api/v1"+path, content)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := noLimit(b.client()).Do(request)
	if err != nil {
		return errors.Join(ErrSilent, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<20))
	if err != nil {
		return err
	}
	if response.StatusCode >= 300 {
		var said refusal
		_ = json.Unmarshal(data, &said)
		if said.Details.Code == "EXECUTION_MODE_UNAVAILABLE" {
			return firstjob.ErrNoDriver
		}
		if len(said.Details.ChangedFiles) > 0 {
			return &firstjob.ChangedSince{Files: said.Details.ChangedFiles}
		}
		return fmt.Errorf("%s %s: %s: %s", method, path, response.Status, said.Error)
	}
	if answer == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, answer)
}

func box(id, more string) string { return "/sandboxes/" + url.PathEscape(id) + more }

// Ready says whether a copy can be made. It wakes nothing.
func (b Boxes) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if b.resting(ctx) {
		return nil
	}
	b.Wake = nil
	var info struct {
		Available          bool            `json:"available"`
		ProtectedExecution json.RawMessage `json:"protectedExecution"`
	}
	if err := b.call(ctx, http.MethodGet, "/driver/info", nil, &info); err != nil {
		return err
	}
	if !info.Available {
		return firstjob.ErrNoDriver
	}
	// Only older servers omit this field. An explicit refusal, null or
	// malformed answer must never fall back to the settings screen.
	if info.ProtectedExecution != nil {
		var protected bool
		if err := json.Unmarshal(info.ProtectedExecution, &protected); err != nil || !protected {
			return firstjob.ErrNoDriver
		}
		return nil
	}
	// Older servers describe containment on the selected driver in the
	// settings response. Tracking by itself is insufficient.
	var options struct {
		Current string `json:"currentDriver"`
		Options []struct {
			ID           string `json:"id"`
			Capabilities struct {
				Filesystem bool `json:"filesystemIsolation"`
				Process    bool `json:"processIsolation"`
				Network    bool `json:"networkIsolation"`
			} `json:"capabilities"`
		} `json:"options"`
	}
	if err := b.call(ctx, http.MethodGet, "/driver/options", nil, &options); err != nil {
		return err
	}
	for _, option := range options.Options {
		c := option.Capabilities
		if option.ID != "" && option.ID == options.Current && c.Filesystem && c.Process && c.Network {
			return nil
		}
	}
	return firstjob.ErrNoDriver
}

func (b Boxes) Try(ctx context.Context, folder string, command []string, env map[string]string) (firstjob.Said, error) {
	var made struct {
		ID string `json:"id"`
	}
	// It only reads what is there, so it does not stand in anybody's way.
	err := b.call(ctx, http.MethodPost, "/sandboxes", map[string]any{
		"scopePath": folder, "projectRoot": folder, "noLock": true, "owner": actor, "tags": []string{"first-job-check"},
	}, &made)
	if err != nil {
		return firstjob.Said{}, err
	}
	if made.ID == "" {
		return firstjob.Said{}, errors.New("there is no copy to run tests on")
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := b.call(ctx, http.MethodDelete, box(made.ID, ""), nil, nil); err != nil {
			slog.Default().Warn("a copy for a check was not thrown away", "copy", made.ID, "error", err)
		}
	}()
	return b.exec(ctx, made.ID, command, env)
}

func (b Boxes) exec(ctx context.Context, id string, command []string, env map[string]string) (firstjob.Said, error) {
	if id == "" {
		return firstjob.Said{}, errors.New("there is no copy to run tests on")
	}
	if len(command) == 0 {
		return firstjob.Said{}, errors.New("there is no test command to run")
	}
	var ran struct {
		ExitCode *int   `json:"exitCode"`
		Stdout   string `json:"stdout"`
		Stderr   string `json:"stderr"`
		TimedOut bool   `json:"timedOut"`
	}
	err := b.call(ctx, http.MethodPost, box(id, "/exec"), map[string]any{
		"command": command[0], "args": command[1:], "env": env, "timeoutSec": int(testTime.Seconds()),
		"executionMode": "protected", "isolationLevel": "full", "allowNetwork": false, "disableHostHome": true,
	}, &ran)
	if err != nil {
		return firstjob.Said{}, err
	}
	if ran.ExitCode == nil {
		return firstjob.Said{}, errors.New("the test command did not report an exit code")
	}
	// The output belongs to the project. Do not put it in service logs.
	if *ran.ExitCode == 127 {
		return firstjob.Said{}, fmt.Errorf("%w: %s", firstjob.ErrTestTool, command[0])
	}
	return firstjob.Said{ExitCode: *ran.ExitCode, Output: ran.Stdout + "\n" + ran.Stderr, TimedOut: ran.TimedOut}, nil
}

type changedFiles map[string]string

func (b Boxes) changed(ctx context.Context, id string) (changedFiles, error) {
	var diff struct {
		Files []struct {
			FilePath   string `json:"filePath"`
			ChangeType string `json:"changeType"`
		} `json:"files"`
	}
	if err := b.call(ctx, http.MethodGet, box(id, "/diff"), nil, &diff); err != nil {
		return nil, err
	}
	files := changedFiles{}
	for _, file := range diff.Files {
		files[file.FilePath] = file.ChangeType
	}
	return files, nil
}

// Again runs the command where the agent worked. What the tests themselves leave
// behind is removed, so it does not end up among the person's files.
func (b Boxes) Again(ctx context.Context, id, folder string, command []string, env map[string]string) (firstjob.Said, error) {
	if id == "" || id == folder {
		return firstjob.Said{}, errors.New("tests must run on a protected copy, never on the original project")
	}
	before, err := b.changed(ctx, id)
	if err != nil {
		return firstjob.Said{}, err
	}
	// The copy may rest since the agent ended. Waking one that is awake is fine.
	if err := b.call(ctx, http.MethodPost, box(id, "/start"), nil, nil); err != nil {
		slog.Default().Info("a copy was not started again", "copy", id, "error", err)
	}
	said, err := b.exec(ctx, id, command, env)
	if err != nil {
		return said, err
	}
	after, err := b.changed(ctx, id)
	if err != nil {
		return said, err
	}
	for path, kind := range after {
		if before[path] != "" {
			continue
		}
		if kind != "added" {
			return said, fmt.Errorf("the tests themselves changed %s", path)
		}
		if err := b.call(ctx, http.MethodDelete, box(id, "/files/content?path=")+url.QueryEscape(path), nil, nil); err != nil {
			return said, err
		}
	}
	return said, nil
}

func (b Boxes) CanUndo(ctx context.Context, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var state struct {
		CanUndo bool `json:"canUndo"`
	}
	err := b.call(ctx, http.MethodGet, box(id, "/undo"), nil, &state)
	return state.CanUndo, err
}

func (b Boxes) Undo(ctx context.Context, id string) error {
	var result struct {
		SandboxID string    `json:"sandboxId"`
		UndoneAt  time.Time `json:"undoneAt"`
	}
	if err := b.call(ctx, http.MethodPost, box(id, "/undo"), map[string]string{"actor": actor}, &result); err != nil {
		return err
	}
	if result.SandboxID != id || result.UndoneAt.IsZero() {
		return errors.New("the copy service did not confirm undo. Check your project before trying again")
	}
	return nil
}

var _ firstjob.Copies = Boxes{}
