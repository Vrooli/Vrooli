package setup

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The rules, their words and the wishes of the first day are data. No app is
// named in this package's code.

//go:embed rules.json
var rulesFile []byte

//go:embed wants.json
var wantsFile []byte

// Words is what rules.json says about one rule.
type Words struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Question string `json:"question"`
	// Said is the line in a list of changes. {choice} stands for the answer.
	Said string `json:"said"`
	// FirstDay says that the first day asks about it.
	FirstDay bool `json:"firstDay"`
	// Personal answers are about the person at this computer, so they are left
	// out of a setup that is handed to somebody else.
	Personal bool              `json:"personal"`
	Labels   map[string]string `json:"labels"`
	Choices  []ClockChoice     `json:"choices"`
	// Owner is the app that keeps this setting, and Path its page for it.
	Owner string `json:"owner"`
	Path  string `json:"path"`
	// Job is what the shared clock runs for this rule.
	Job *Job `json:"job"`
	// Profile names the way of working that this rule reads.
	Profile string `json:"profile"`
}

// ClockChoice is an answer with a time. Without a time the clock does nothing.
type ClockChoice struct {
	Value  string   `json:"value"`
	Label  string   `json:"label"`
	Said   string   `json:"said"`
	Detail string   `json:"detail"`
	At     string   `json:"at"`
	Days   []string `json:"days"`
}

// Job is one line on the shared clock.
type Job struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	App     string   `json:"app"`
	Command []string `json:"command"`
}

type rulesData struct {
	Comment   string     `json:"$comment"`
	Paragraph []string   `json:"paragraph"`
	Rules     []Words    `json:"rules"`
	Agents    agentsData `json:"agents"`
}

type wantData struct {
	ID       string `json:"id"`
	Sentence string `json:"sentence"`
	App      string `json:"app"`
	StaysOn  bool   `json:"stays_on"`
	// DesktopRequirement names work beyond installing a local, on-demand
	// package. Keep the task deferred until its owner can verify it.
	DesktopRequirement string `json:"desktop_requirement"`
}

var (
	data  = mustRead[rulesData](rulesFile)
	wants = mustRead[struct {
		Comment string     `json:"$comment"`
		Wants   []wantData `json:"wants"`
	}](wantsFile).Wants
)

func mustRead[T any](file []byte) T {
	var value T
	decoder := json.NewDecoder(bytes.NewReader(file))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		panic(fmt.Sprintf("a data file of the setup is wrong: %v", err))
	}
	return value
}

// WordsFor returns the words of one rule.
func WordsFor(id string) Words {
	index := slices.IndexFunc(data.Rules, func(words Words) bool { return words.ID == id })
	if index < 0 {
		panic("rules.json has no rule " + id)
	}
	return data.Rules[index]
}

func fill(text, name, value string) string {
	return strings.ReplaceAll(text, "{"+name+"}", value)
}
