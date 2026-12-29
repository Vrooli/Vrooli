package controlplane

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/vrooli/vrooli/internal/runtimesupervisor"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// maxCommandOutput is how much of the end of a command's output is kept.
const maxCommandOutput = 4 << 10

// vrooli runs the installed vrooli command and returns the end of what it said.
// Starting and stopping goes through it so that what it starts belongs to the
// runtime and not to whoever holds this door.
func (d *Door) vrooli(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) != 3 || args[0] != "scenario" || args[1] != "start" {
		return d.vrooliTo(ctx, nil, args...)
	}
	// The structured result can exceed the diagnostic tail. Read stdout
	// separately so even a long warning on stderr cannot change a verdict.
	var result bytes.Buffer
	said, err := d.vrooliTo(ctx, &result, args...)
	if err != nil && confirmedDegradedStart(args[2], result.Bytes(), err) {
		return said, nil
	}
	return said, err
}

// ScenarioLifecycleItem defines exit 2 as a successful start with reduced
// health. Usage errors can also exit 2. Only accept the requested app's
// successful receipt. Its health remains visible in the runtime registry.
func confirmedDegradedStart(id string, data []byte, err error) bool {
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		return false
	}
	var response cliv1.ScenarioLifecycleResponse
	decoder := protojson.UnmarshalOptions{DiscardUnknown: true}
	if decoder.Unmarshal(data, &response) != nil || !response.Success || len(response.Scenarios) != 1 {
		return false
	}
	app := response.Scenarios[0]
	if app.Name != id || app.Verdict != scenarioruntime.HealthStatusDegraded ||
		(app.Status != "started" && app.Status != "already_running") {
		return false
	}
	op := app.Operation
	return op == nil || (op.Scenario == id && op.Operation == "start" &&
		op.Status == "succeeded" && op.Verdict == app.Verdict && op.Error == "")
}

// ask runs the installed vrooli command and reads its whole answer into answer.
func (d *Door) ask(ctx context.Context, answer any, args ...string) error {
	var whole bytes.Buffer
	if _, err := d.vrooliTo(ctx, &whole, args...); err != nil {
		return err
	}
	return json.Unmarshal(whole.Bytes(), answer)
}

// vrooliTo also writes what the command answers, without its warnings, to answer.
func (d *Door) vrooliTo(ctx context.Context, answer io.Writer, args ...string) ([]byte, error) {
	if d.command != nil {
		said, err := d.command(ctx, args...)
		if answer != nil {
			_, _ = answer.Write(said)
		}
		return said, err
	}
	program, _, err := runtimesupervisor.ExecutablePath(d.home, lookedUpVrooli())
	if err != nil {
		return nil, fmt.Errorf("find the vrooli command: %w", err)
	}
	command := shell.NewCommandContext(ctx, program, append(args, "--json")...)
	command.Dir, command.Stdout = d.root, answer
	said, err := runCommand(ctx, command)
	var failed *CommandError
	if errors.As(err, &failed) {
		failed.Reason = failureReason(said)
	}
	return said, err
}

// failureReason is what a vrooli command gives as the reason in its last line,
// or "" when that is not one plain line.
func failureReason(said []byte) string {
	said = bytes.TrimSpace(said)
	var answer struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(said[bytes.LastIndexByte(said, '\n')+1:], &answer) != nil {
		return ""
	}
	if strings.ContainsAny(answer.Error, "\n\r") {
		return ""
	}
	return answer.Error
}

func lookedUpVrooli() string {
	path, err := exec.LookPath("vrooli")
	if err != nil {
		return ""
	}
	return path
}

// runCommand keeps the end of both outputs together: the reason of a failure is
// usually the last thing a program says.
func runCommand(ctx context.Context, command *exec.Cmd) ([]byte, error) {
	said := &shell.Tail{Limit: maxCommandOutput}
	command.Stderr = said
	if command.Stdout == nil {
		command.Stdout = said
	} else {
		command.Stdout = io.MultiWriter(command.Stdout, said)
	}
	if command.Env == nil {
		command.Env = os.Environ()
	}
	err := command.Run()
	if err == nil {
		return said.Bytes(), nil
	}
	if ctx.Err() != nil {
		return said.Bytes(), ctx.Err()
	}
	return said.Bytes(), &CommandError{Detail: strings.TrimSpace(said.String()), cause: err}
}

// CommandError is a command that failed. Its text is one plain line for a
// person; Detail is the end of what the command printed, for a log.
type CommandError struct {
	// Reason is the command's own one-line reason. Empty: it gave none.
	Reason string
	Detail string
	cause  error
}

func (e *CommandError) Error() string {
	if e.Reason == "" {
		return "it stopped with an error"
	}
	return e.Reason
}

func (e *CommandError) Unwrap() error { return e.cause }
