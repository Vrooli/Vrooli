package firstjob

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The jobs, and how a project says what its tests are, are data. No app and no
// kind of project is named in this package's code.

//go:embed jobs.json
var jobsFile []byte

//go:embed toolkits.json
var toolkitsFile []byte

type jobData struct {
	ID string `json:"id"`
	// App is the app this is the first job of. AgentApp gives work to coding
	// agents, and CopyApp keeps the copies they work on.
	App       string     `json:"app"`
	AgentApp  string     `json:"agent_app"`
	CopyApp   string     `json:"copy_app"`
	Paragraph []string   `json:"paragraph"`
	Title     string     `json:"title"`
	Rules     []ruleData `json:"rules"`
	Prompt    string     `json:"prompt"`
}

type ruleData struct {
	ID       string       `json:"id"`
	Question string       `json:"question"`
	Choices  []choiceData `json:"choices"`
}

type choiceData struct {
	Value  string `json:"value"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type toolkit struct {
	ID string `json:"id"`
	// File names the kind of project; Also are other files that name it too.
	File string   `json:"file"`
	Also []string `json:"also"`
	// Script must be in the file's list of scripts, and Folder must be there.
	Script  string   `json:"script"`
	Folder  []string `json:"folder"`
	Command []string `json:"command"`
	// Shown is the command for a person or an agent, when it differs.
	Shown string `json:"shown"`
	// Locks replace the command when their file is there.
	Locks map[string][]string `json:"locks"`
	Env   map[string]string   `json:"env"`
	// Events says that the output is one JSON event per line. Count reads numbers
	// from plain output; the first pair that matches is used.
	Events bool        `json:"events"`
	Count  []countData `json:"count"`
}

type countData struct {
	Passed string `json:"passed"`
	Failed string `json:"failed"`
}

type jobsData struct {
	Comment      string    `json:"$comment"`
	ClockApp     string    `json:"clock_app"`
	ClockCommand []string  `json:"clock_command"`
	Jobs         []jobData `json:"jobs"`
}

type toolkitsData struct {
	Comment string `json:"$comment"`
	// Skip are folders that never hold a person's own project. AskFirst are
	// folders where looking makes the system ask the person a question.
	Skip     []string            `json:"skip"`
	AskFirst map[string][]string `json:"ask_first"`
	Toolkits []toolkit           `json:"toolkits"`
}

var (
	jobs = mustRead[jobsData](jobsFile)
	kits = mustRead[toolkitsData](toolkitsFile)
)

func mustRead[T any](file []byte) T {
	var value T
	decoder := json.NewDecoder(bytes.NewReader(file))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		panic(fmt.Sprintf("a data file of the first jobs is wrong: %v", err))
	}
	return value
}

func jobFor(match func(jobData) bool) (jobData, bool) {
	at := slices.IndexFunc(jobs.Jobs, match)
	if at < 0 {
		return jobData{}, false
	}
	return jobs.Jobs[at], true
}

func jobByID(id string) (jobData, bool) {
	return jobFor(func(job jobData) bool { return job.ID == id })
}

// Apps names the apps that the first jobs work with.
func Apps() (agents, copies string) { return jobs.Jobs[0].AgentApp, jobs.Jobs[0].CopyApp }

// RequiredApps names the services needed for the first job. They can be
// optional for opening the app itself and still essential for that job.
func RequiredApps(app string) []string {
	job, ok := jobFor(func(job jobData) bool { return job.App == app })
	if !ok {
		return nil
	}
	return []string{job.AgentApp, job.CopyApp}
}

func fill(text string, values map[string]string) string {
	for name, value := range values {
		text = strings.ReplaceAll(text, "{"+name+"}", value)
	}
	return text
}

// ClockCommand is the terminal's command that starts a job without a screen.
func ClockCommand() []string { return slices.Clone(jobs.ClockCommand) }
