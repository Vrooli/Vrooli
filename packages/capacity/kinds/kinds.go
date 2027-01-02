// Package kinds holds the ready-made kinds of work a person can queue, as
// data: what each runs, needs, takes and gives back, and what must be installed
// for it.
//
// The computer that runs a kind turns it into a command itself, from its own
// copy of this list. A caller sends only a kind and its inputs, so asking for a
// ready-made kind never lets the caller choose the command.
package kinds

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

//go:embed kinds.json
var kindsJSON []byte

// Input types.
const (
	InputText   = "text"
	InputFile   = "file"
	InputFolder = "folder"
	InputChoice = "choice"
)

// Where the choices of an input come from. Both are Model Forge's own records
// on the computer that runs the work.
const (
	FromModels = "model-forge-models"
	FromJobs   = "model-forge-jobs"
)

// ErrInput marks an input a kind cannot take.
var ErrInput = errors.New("that input cannot be used")

// ErrNotInstalled marks a kind whose program this computer does not have.
var ErrNotInstalled = errors.New("not installed on this computer")

// Kind is one ready-made kind of work.
type Kind struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Icon  string `json:"icon"`
	Takes string `json:"takes"`
	Gives string `json:"gives"`
	// AlwaysOn work never ends by itself.
	AlwaysOn bool `json:"always_on"`
	// SelfAdmits work takes its own room once it runs.
	SelfAdmits bool `json:"self_admits"`
	// Typed is the kind whose command a person writes.
	Typed    bool     `json:"typed"`
	Guess    Guess    `json:"need"`
	Inputs   []Input  `json:"inputs"`
	Argv     []string `json:"argv"`
	Requires Requires `json:"requires"`
}

// Guess is what the kind needs when nothing better is known.
type Guess struct {
	Cores        float64 `json:"cores"`
	MemoryGiB    float64 `json:"memory_gib"`
	GPUMemoryGiB float64 `json:"gpu_memory_gib"`
	Minutes      float64 `json:"minutes"`
}

// Demand is the guess as the queue asks for it.
func (g Guess) Demand() capacity.Demand {
	return capacity.Demand{CPUMilli: int64(g.Cores * 1000), RAMBytes: int64(g.MemoryGiB * (1 << 30)), VRAMBytes: int64(g.GPUMemoryGiB * (1 << 30))}
}

// Expected is how long the kind takes when nothing better is known.
func (g Guess) Expected() time.Duration { return time.Duration(g.Minutes * float64(time.Minute)) }

// Input is one value a kind takes.
type Input struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Default  string `json:"default"`
	// Pattern is what a text value must match as a whole.
	Pattern string `json:"pattern"`
	// From names where a choice's values come from.
	From string `json:"from"`
}

// Requires is the program a kind runs and how to get it, in a person's words.
type Requires struct {
	Program string `json:"program"`
	Install string `json:"install"`
}

var all = func() []Kind {
	var out []Kind
	if err := json.Unmarshal(kindsJSON, &out); err != nil {
		panic(fmt.Sprintf("kinds.json: %v", err))
	}
	return out
}()

// All lists the kinds in the order people see them.
func All() []Kind { return slices.Clone(all) }

// Get returns one kind.
func Get(id string) (Kind, bool) {
	for _, kind := range all {
		if kind.ID == id {
			return kind, true
		}
	}
	return Kind{}, false
}

// Host is what resolving a kind asks the computer it will run on. The zero
// value asks the real one.
type Host struct {
	LookPath func(string) (string, error)
	Stat     func(string) (os.FileInfo, error)
	HomeDir  func() (string, error)
	Models   Models
}

func (h Host) withDefaults() Host {
	if h.LookPath == nil {
		h.LookPath = exec.LookPath
	}
	if h.Stat == nil {
		h.Stat = os.Stat
	}
	if h.HomeDir == nil {
		h.HomeDir = os.UserHomeDir
	}
	if h.Models == nil {
		h.Models = ModelForge{}
	}
	return h
}

// Resolved is a kind made ready to run on this computer.
type Resolved struct {
	Argv []string
	// Need is what the chosen model needs, when the kind has one. A zero pool
	// says nothing.
	Need capacity.Demand
}

// Resolve turns a kind and its inputs into the command this computer runs.
func (k Kind) Resolve(host Host, inputs map[string]string) (Resolved, error) {
	if k.Typed || len(k.Argv) == 0 {
		return Resolved{}, fmt.Errorf("%w: %s has no command of its own", ErrInput, k.Name)
	}
	host = host.withDefaults()
	for id := range inputs {
		if !slices.ContainsFunc(k.Inputs, func(input Input) bool { return input.ID == id }) {
			return Resolved{}, fmt.Errorf("%w: %s takes no %q", ErrInput, k.Name, id)
		}
	}
	if _, err := host.LookPath(k.Requires.Program); err != nil {
		return Resolved{}, fmt.Errorf("%s is %w. Install %s", k.Requires.Program, ErrNotInstalled, k.Requires.Install)
	}
	var out Resolved
	values := make([]string, 0, 2*len(k.Inputs))
	for _, input := range k.Inputs {
		value := strings.TrimSpace(inputs[input.ID])
		if value == "" {
			value = input.Default
		}
		if value == "" {
			return Resolved{}, fmt.Errorf("%w: choose %s", ErrInput, input.Label)
		}
		value, need, err := input.resolve(host, value)
		if err != nil {
			return Resolved{}, fmt.Errorf("%s: %w", input.Label, err)
		}
		out.Need.RAMBytes = max(out.Need.RAMBytes, need.RAMBytes)
		out.Need.VRAMBytes = max(out.Need.VRAMBytes, need.VRAMBytes)
		out.Need.CPUMilli = max(out.Need.CPUMilli, need.CPUMilli)
		values = append(values, "{"+input.ID+"}", value)
	}
	fill := strings.NewReplacer(values...)
	for _, arg := range k.Argv {
		out.Argv = append(out.Argv, fill.Replace(arg))
	}
	return out, nil
}

// resolve checks one value. No value can become an option or a second
// argument: each fills one argument, and none may begin with a dash.
func (i Input) resolve(host Host, value string) (string, capacity.Demand, error) {
	none := capacity.Demand{}
	if strings.HasPrefix(value, "-") || strings.ContainsAny(value, "\x00\n\r") {
		return "", none, ErrInput
	}
	switch i.Type {
	case InputFile, InputFolder:
		path, err := absolutePath(host, value)
		if err != nil {
			return "", none, err
		}
		info, err := host.Stat(path)
		if err != nil {
			return "", none, fmt.Errorf("%w: this computer has no %s", ErrInput, path)
		}
		if info.IsDir() != (i.Type == InputFolder) {
			return "", none, fmt.Errorf("%w: %s is not a %s", ErrInput, path, i.Type)
		}
		return path, none, nil
	case InputChoice:
		choice, err := host.Models.Find(i.From, value)
		if err != nil {
			return "", none, err
		}
		return choice.Value, choice.Need, nil
	default:
		if i.Pattern != "" {
			matched, err := regexp.MatchString(`\A(?:`+i.Pattern+`)\z`, value)
			if err != nil || !matched {
				return "", none, fmt.Errorf("%w: %q", ErrInput, value)
			}
		}
		return value, none, nil
	}
}

func absolutePath(host Host, value string) (string, error) {
	if rest, ok := strings.CutPrefix(value, "~/"); ok {
		home, err := host.HomeDir()
		if err != nil {
			return "", err
		}
		value = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(value) {
		return "", fmt.Errorf("%w: give the full path", ErrInput)
	}
	return filepath.Clean(value), nil
}
