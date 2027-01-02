package operatorstate

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ClockJob is one thing the shared clock does: at a local time it wakes App
// and runs one command from that app's own command list.
type ClockJob struct {
	// Title is what a person called it, for example "Back up my photos".
	Title string `json:"title,omitempty"`
	App   string `json:"app"`
	// Command is the app's command and its arguments, without the program name:
	// ["backup", "run"]. The first words must name a command in the app's list.
	Command  []string   `json:"command"`
	Schedule ClockTimes `json:"schedule"`
	On       bool       `json:"on"`
}

// ClockTimes is when a job runs, in this computer's local time.
type ClockTimes struct {
	// At is a 24-hour clock time, "02:00".
	At string `json:"at"`
	// Days limits it to some days, "mon" to "sun". Empty means every day.
	Days []string `json:"days,omitempty"`
}

var clockJobID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

var clockDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

const (
	maxClockJobs       = 200
	maxClockJobWords   = 64
	maxClockJobTextLen = 4096
	clockTimeLayout    = "15:04"
)

// Validate checks everything that can be known without looking at the app.
func (j ClockJob) Validate() error {
	if strings.TrimSpace(j.App) == "" {
		return errors.New("a job needs an app")
	}
	if len(j.Command) == 0 || strings.TrimSpace(j.Command[0]) == "" {
		return errors.New("a job needs a command to run")
	}
	if len(j.Command) > maxClockJobWords {
		return fmt.Errorf("a job's command can have at most %d words", maxClockJobWords)
	}
	size := len(j.Title)
	for _, word := range j.Command {
		size += len(word)
		if strings.ContainsRune(word, 0) {
			return errors.New("a job's command contains an invalid character")
		}
	}
	if size > maxClockJobTextLen {
		return errors.New("a job's command is too long")
	}
	return j.Schedule.Validate()
}

// Validate checks the clock time and the day names.
func (t ClockTimes) Validate() error {
	if parsed, err := time.Parse(clockTimeLayout, t.At); err != nil || parsed.Format(clockTimeLayout) != t.At {
		return fmt.Errorf("%q is not a clock time; write it like 02:00", t.At)
	}
	for _, day := range t.Days {
		if !slices.Contains(clockDays, day) {
			return fmt.Errorf("%q is not a day; use mon, tue, wed, thu, fri, sat or sun", day)
		}
	}
	return nil
}

// Next is the first time after `after` that the job is due, in after's own
// location. A time the clocks skip in spring runs at the moment they jump to;
// a time that happens twice in autumn runs once, the first time.
func (t ClockTimes) Next(after time.Time) (time.Time, error) {
	if err := t.Validate(); err != nil {
		return time.Time{}, err
	}
	at, _ := time.Parse(clockTimeLayout, t.At)
	for offset := range 9 {
		day := time.Date(after.Year(), after.Month(), after.Day()+offset, at.Hour(), at.Minute(), 0, 0, after.Location())
		if len(t.Days) > 0 && !slices.Contains(t.Days, clockDays[day.Weekday()]) {
			continue
		}
		if day.After(after) {
			return day, nil
		}
	}
	return time.Time{}, errors.New("the job has no next time")
}

func validateClockJobs(jobs map[string]ClockJob) error {
	if len(jobs) > maxClockJobs {
		return fmt.Errorf("there can be at most %d jobs", maxClockJobs)
	}
	for id, job := range jobs {
		if !clockJobID.MatchString(id) {
			return fmt.Errorf("%q cannot name a job; use small letters, digits and dashes", id)
		}
		if err := job.Validate(); err != nil {
			return fmt.Errorf("job %s: %w", id, err)
		}
	}
	return nil
}
