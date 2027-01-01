// Package planning validates each complete scheduling change as one version.
// A date move and its dependents must succeed or fail together.
package planning

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Board struct {
	Limit int    `json:"limit"`
	Tasks []Task `json:"tasks"`
}

type Task struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Type     int    `json:"type"`
	Min      int    `json:"min"`
	Day      string `json:"day"`
	Target   string `json:"target"`
	After    string `json:"after"`
	Path     string `json:"path"`
	Question string `json:"question"`
	Proof    string `json:"proof"`
	Receipt  string `json:"receipt"`
	Body     string `json:"body"`
}

var key = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

func date(d string) bool {
	_, err := time.Parse(time.DateOnly, d)
	return err == nil && d >= "1000-01-01"
}

func Validate(raw json.RawMessage) error {
	var b Board
	if json.Unmarshal(raw, &b) != nil || b.Tasks == nil || len(b.Tasks) > 1000 || b.Limit < 1 || b.Limit > 10080 {
		return errors.New("set a weekly budget of 1–10,080 minutes and keep up to 1,000 briefs")
	}
	tasks := map[string]Task{}
	for _, t := range b.Tasks {
		if !key.MatchString(t.ID) || tasks[t.ID].ID != "" {
			return errors.New("each brief needs a unique id")
		}
		if !date(t.Day) || t.Target != "" && (!date(t.Target) || t.Target < t.Day) {
			return errors.New("choose a review date on or before the publication target")
		}
		if strings.TrimSpace(t.Title) == "" || strings.TrimSpace(t.Proof) == "" || t.Type < 0 || t.Type > 5 || t.Min < 1 || t.Min > 480 {
			return errors.New("each brief needs a title, review criteria and 1–480 minutes")
		}
		if t.Type <= 1 && (strings.TrimSpace(t.Question) == "" || t.Path == "") {
			return errors.New("include a reader question and the proposed page path")
		}
		if t.Path != "" {
			u, err := url.ParseRequestURI(t.Path)
			if err != nil || !strings.HasPrefix(t.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(t.Path, "?# \\") || strings.Contains(u.Path, "\\") {
				return errors.New("use a page path starting with a single slash, without a query or fragment")
			}
		}
		tasks[t.ID] = t
	}
	for _, t := range b.Tasks {
		for depth := 0; t.After != ""; depth++ {
			p, ok := tasks[t.After]
			if !ok || depth >= len(tasks) {
				return errors.New("choose a prerequisite that exists and does not depend on this item")
			}
			if p.Day > t.Day {
				return errors.New("review prerequisites first")
			}
			if strings.TrimSpace(t.Receipt) != "" && strings.TrimSpace(p.Receipt) == "" {
				return errors.New("check the prerequisite before closing this review")
			}
			t = p
		}
	}
	return nil
}
