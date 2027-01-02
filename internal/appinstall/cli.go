package appinstall

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/vrooli/vrooli/internal/appdata"
)

// Line is one line of what the vrooli command prints for another program.
// Exactly one field is set. The last line has Outcome, Plan, Site or Failure.
type Line struct {
	Progress   *Progress      `json:"progress,omitempty"`
	Plan       *Plan          `json:"plan,omitempty"`
	Outcome    *Outcome       `json:"outcome,omitempty"`
	Site       *SiteStatus    `json:"site,omitempty"`
	Source     *SourcePackage `json:"source,omitempty"`
	Provenance *Provenance    `json:"provenance,omitempty"`
	Failure    *Failure       `json:"failure,omitempty"`
}

// Failure carries an error across the two programs.
type Failure struct {
	// Code is plan_changed, blocked, busy, needs_person or failed.
	Code     string `json:"code"`
	Sentence string `json:"sentence"`
	// Detail is what the system said, for somebody who looks closer.
	Detail string `json:"detail,omitempty"`
}

var failureCodes = map[string]error{"plan_changed": ErrPlanChanged, "blocked": ErrBlocked, "busy": ErrBusy, "needs_person": ErrNeedsPerson}

// NewFailure describes err for another program.
func NewFailure(err error) Failure {
	made := Failure{Code: "failed", Sentence: err.Error()}
	var more *DetailError
	if errors.As(err, &more) && more.Detail != nil {
		made.Detail = more.Detail.Error()
	}
	for code, known := range failureCodes {
		if errors.Is(err, known) {
			made.Code = code
		}
	}
	return made
}

func (f Failure) err() error {
	known, ok := failureCodes[f.Code]
	if f.Detail != "" {
		return &DetailError{Sentence: appdata.Refusal(f.Sentence), Detail: errors.Join(known, errors.New(f.Detail))}
	}
	if !ok {
		return errors.New(f.Sentence)
	}
	return failure{sentence: f.Sentence, known: known}
}

type failure struct {
	sentence string
	known    error
}

func (f failure) Error() string { return f.sentence }
func (f failure) Unwrap() error { return f.known }

// CLI is an Operator for programs that are not the control plane: it asks the
// vrooli command to do the work and reads its answer.
type CLI struct {
	// Binary is the vrooli command. Empty means "vrooli" from the PATH.
	Binary string
	// Env replaces the environment when it is set.
	Env []string
}

var _ Operator = CLI{}
var _ SourceOperator = CLI{}

// Refresh implements Operator.
func (c CLI) Refresh(ctx context.Context) (SiteStatus, error) {
	last, err := c.run(ctx, nil, "offers", "--refresh")
	if err != nil {
		return SiteStatus{}, err
	}
	if last.Site == nil {
		return SiteStatus{}, errUnexpected
	}
	return *last.Site, nil
}

// Plan implements Operator.
func (c CLI) Plan(ctx context.Context, wish Wish) (Plan, error) {
	args, err := wish.arguments()
	if err != nil {
		return Plan{}, err
	}
	last, err := c.run(ctx, nil, args...)
	if err != nil {
		return Plan{}, err
	}
	if last.Plan == nil {
		return Plan{}, errUnexpected
	}
	return *last.Plan, nil
}

// Apply implements Operator.
func (c CLI) Apply(ctx context.Context, wish Wish, digest string, report func(Progress)) (Outcome, error) {
	args, err := wish.arguments()
	if err != nil {
		return Outcome{}, err
	}
	last, err := c.run(ctx, report, append(args, "--plan", digest)...)
	if err != nil {
		return Outcome{}, err
	}
	if last.Outcome == nil {
		return Outcome{}, errUnexpected
	}
	return *last.Outcome, nil
}

var errUnexpected = errors.New("the vrooli command gave an answer that does not fit the question")

// InspectSource implements SourceOperator through the same chosen vrooli
// command that plans and applies the package. The locator only ever travels in
// the request and CLI arguments, never in the answer or an error.
func (c CLI) InspectSource(ctx context.Context, app, location string) (SourcePackage, error) {
	args := []string{"source-inspect"}
	if strings.TrimSpace(app) != "" {
		args = append(args, strings.TrimSpace(app))
	}
	args = append(args, "--source", location)
	last, err := c.run(ctx, nil, args...)
	if err != nil {
		return SourcePackage{}, err
	}
	if last.Source == nil {
		return SourcePackage{}, errUnexpected
	}
	return *last.Source, nil
}

// Provenance implements SourceOperator for an installed package release.
func (c CLI) Provenance(ctx context.Context, app string) (Provenance, error) {
	if strings.TrimSpace(app) == "" || strings.HasPrefix(app, "-") {
		return Provenance{}, errors.New("that is not the id of an app")
	}
	last, err := c.run(ctx, nil, "source-provenance", app)
	if err != nil {
		return Provenance{}, err
	}
	if last.Provenance == nil {
		return Provenance{}, errUnexpected
	}
	return *last.Provenance, nil
}

// verbs are the command's words for each action.
var verbs = map[Action]string{ActionAdd: "add", ActionUpdate: "update", ActionGoBack: "go-back", ActionRemove: "remove"}

func (w Wish) arguments() ([]string, error) {
	verb, ok := verbs[w.Action]
	if !ok || w.App == "" || strings.HasPrefix(w.App, "-") {
		return nil, fmt.Errorf("%q cannot be asked for %q", w.Action, w.App)
	}
	if err := w.check(); err != nil {
		return nil, err
	}
	args := []string{verb, w.App}
	return append(args, w.Flags()...), nil
}

// Flags are the command's words for the rest of the wish.
func (w Wish) Flags() []string {
	var flags []string
	if w.DeleteData {
		flags = append(flags, "--delete-data")
	}
	if w.SetMineAside {
		flags = append(flags, "--set-mine-aside")
	}
	if w.Release != "" {
		flags = append(flags, "--copy", w.Release)
	}
	if w.DataCopy != "" {
		flags = append(flags, "--data", w.DataCopy)
	}
	if w.WithoutCopy {
		flags = append(flags, "--without-copy")
	}
	if w.TryAgain {
		flags = append(flags, "--try-again")
	}
	if w.DeleteCopy != "" {
		flags = append(flags, "--delete-copy", w.DeleteCopy)
	}
	if w.Source != "" {
		flags = append(flags, "--source", w.Source)
	}
	return flags
}

// run reads lines as they come and returns the last one.
func (c CLI) run(ctx context.Context, report func(Progress), args ...string) (Line, error) {
	binary := c.Binary
	if binary == "" {
		binary = "vrooli"
	}
	command := exec.CommandContext(ctx, binary, append(append([]string{"scenario"}, args...), "--json")...)
	command.Env = c.Env
	var complaint bytes.Buffer
	command.Stderr = &complaint
	output, err := command.StdoutPipe()
	if err != nil {
		return Line{}, err
	}
	if err := command.Start(); err != nil {
		return Line{}, err
	}
	var last Line
	lines := bufio.NewScanner(output)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var line Line
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			continue
		}
		if line.Progress != nil {
			if report != nil {
				report(*line.Progress)
			}
			continue
		}
		last = line
	}
	err = errors.Join(lines.Err(), command.Wait())
	if last.Failure != nil {
		failure := *last.Failure
		failure.Sentence = redactPrivateArguments(failure.Sentence, args)
		failure.Detail = redactPrivateArguments(failure.Detail, args)
		return Line{}, failure.err()
	}
	if err != nil {
		text := redactPrivateArguments(strings.TrimSpace(complaint.String()), args)
		return Line{}, fmt.Errorf("vrooli scenario %s: %w: %s", args[0], err, text[max(0, len(text)-500):])
	}
	return last, nil
}

// redactPrivateArguments removes a --source value from anything the child
// command says. A source locator is private even when a wrapper or usage
// failure prints the command it was given.
func redactPrivateArguments(text string, args []string) string {
	for i := 0; i < len(args); i++ {
		var value string
		switch {
		case args[i] == "--source" && i+1 < len(args):
			value = args[i+1]
		case strings.HasPrefix(args[i], "--source="):
			value = strings.TrimPrefix(args[i], "--source=")
		}
		if value != "" {
			text = strings.ReplaceAll(text, value, "<same source>")
		}
	}
	return text
}
