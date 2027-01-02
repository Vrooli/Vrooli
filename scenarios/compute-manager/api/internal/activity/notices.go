package activity

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"compute-manager/internal/plain"
)

// recentEnd bounds which ends are still news.
const recentEnd = 24 * time.Hour

// Rows of activity_notices_sent that are more than the name of a told fact.
const (
	// openPrefix marks facts that are forgotten once they stop being true, so
	// that the same trouble coming back is told again.
	openPrefix = "open|"
	// triedPrefix marks a notice whose answer has not come yet.
	triedPrefix = "tried|"
	// gonePrefix marks when a fact stopped being true.
	gonePrefix = "gone|"
)

// settled is how long trouble has to be gone before its return is news. It
// keeps what comes and goes from being told every minute.
const settled = time.Hour

// Notice is one message for one person.
type Notice struct {
	Recipient string
	// Key makes a repeated send one notice. Notification Hub refuses a key it
	// knows with anything else changed, the expiry included.
	Key, Title, Body string
	Expires          time.Time
}

// Sender delivers a notice.
type Sender interface {
	Send(ctx context.Context, n Notice) error
}

// Notifier tells a person about open facts, ended rentals and savings.
type Notifier struct {
	Store   *Store
	Sources []Source
	Sender  Sender
}

// Run checks once a minute until the context ends.
func (n *Notifier) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := n.Check(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("notices could not be sent; will retry", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Check sends every notice that is due and not yet sent.
func (n *Notifier) Check(ctx context.Context) error {
	settings, err := n.Store.Settings(ctx)
	if err != nil || settings.Recipient == "" {
		return err
	}
	m, err := n.recall(ctx)
	if err != nil {
		return err
	}
	open, problems := NeedsYou(ctx, n.Sources)
	due := map[string]Entry{}
	current := map[string]bool{}
	for _, e := range open {
		which := e.Which
		if which == "" {
			which = e.At.UTC().Format(time.RFC3339)
		}
		fact := openPrefix + e.Kind + "|" + e.SubjectID + "|" + which
		switch e.Kind {
		case OverLimit:
			fact = overFact(e, m.known)
		case NotAnswering:
			fact = silentFact(e, m.known)
		}
		current[fact] = true
		wanted := settings.NeedsYou
		if e.Kind == Saving {
			wanted = settings.Savings
		}
		if wanted && !m.sent[fact] {
			due[fact] = e
		}
	}
	if settings.RentalEnded {
		ended, err := n.Store.Since(ctx, Ended, n.Store.now().Add(-recentEnd))
		if err != nil {
			return err
		}
		for _, e := range ended {
			if fact := Ended + "|" + e.ID; !m.sent[fact] {
				due[fact] = e
			}
		}
	}
	for fact, s := range m.gone {
		if current[fact] {
			if err := n.Store.forgetSent(ctx, s.row); err != nil {
				return err
			}
		}
	}
	// A fact that could not be read may still be true, so none counts as gone
	// while any source is failing.
	if len(problems) == 0 {
		for fact := range m.known {
			if _, gone := m.gone[fact]; !gone && !current[fact] && strings.HasPrefix(fact, openPrefix) {
				if err := n.Store.markSent(ctx, gonePrefix+n.Store.now().Format(time.RFC3339)+"|"+fact); err != nil {
					return err
				}
			}
		}
	}
	if len(due) == 0 {
		return nil
	}
	var failures []error
	for fact, e := range due {
		try, begun := m.tried[fact]
		if !begun || try.Notice.Recipient != settings.Recipient {
			if begun {
				if err := n.Store.forgetSent(ctx, try.row); err != nil {
					return err
				}
			}
			if try, err = n.begin(ctx, settings.Recipient, fact, e); err != nil {
				return err
			}
		}
		if err := n.Sender.Send(ctx, try.Notice); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := errors.Join(n.Store.markSent(ctx, fact), n.Store.forgetSent(ctx, try.row)); err != nil {
			return err
		}
	}
	problem := ""
	if len(failures) > 0 {
		problem = "Notification Hub did not accept the last notice: " + plain.Of(failures[0], "it is not answering")
	}
	return errors.Join(append(failures, n.Store.setProblem(ctx, problem))...)
}

// attempt is one notice from its first send until the answer comes.
type attempt struct {
	Fact   string
	Notice Notice
	row    string
}

// begin writes a notice down before it is first sent, so that every repeat
// says the same, also when the app starts again in between.
func (n *Notifier) begin(ctx context.Context, recipient, fact string, e Entry) (attempt, error) {
	now := n.Store.now().Truncate(time.Second)
	title, body := words(e)
	// Another occurrence of the same fact begins at another time.
	key := sha256.Sum256([]byte(strings.Join([]string{recipient, fact, now.Format(time.RFC3339)}, "\x00")))
	try := attempt{Fact: fact, Notice: Notice{Recipient: recipient, Key: fmt.Sprintf("compute-%x", key), Title: title, Body: body, Expires: now.Add(recentEnd)}}
	text, err := json.Marshal(try)
	if err != nil {
		return try, err
	}
	try.row = triedPrefix + string(text)
	return try, n.Store.markSent(ctx, try.row)
}

type since struct {
	at  time.Time
	row string
}

// memory is what was told or tried. known holds the facts of both.
type memory struct {
	sent, known map[string]bool
	tried       map[string]attempt
	gone        map[string]since
}

// recall reads what was told, and forgets what is over.
func (n *Notifier) recall(ctx context.Context) (memory, error) {
	m := memory{map[string]bool{}, map[string]bool{}, map[string]attempt{}, map[string]since{}}
	rows, err := n.Store.sent(ctx)
	if err != nil {
		return m, err
	}
	now := n.Store.now()
	for row := range rows {
		if text, ok := strings.CutPrefix(row, triedPrefix); ok {
			try := attempt{row: row}
			if err := json.Unmarshal([]byte(text), &try); err != nil {
				return m, fmt.Errorf("read a notice that was tried: %w", err)
			}
			// The Hub takes nothing that has expired. Trouble that is still
			// there gets a new notice, with its own key.
			if !now.Before(try.Notice.Expires) {
				if err := n.Store.forgetSent(ctx, row); err != nil {
					return m, err
				}
				continue
			}
			m.tried[try.Fact], m.known[try.Fact] = try, true
		} else if text, ok := strings.CutPrefix(row, gonePrefix); ok {
			when, fact, _ := strings.Cut(text, "|")
			at, err := time.Parse(time.RFC3339, when)
			if err != nil {
				return m, fmt.Errorf("read when a fact went: %w", err)
			}
			m.gone[fact] = since{at, row}
		} else {
			m.sent[row], m.known[row] = true, true
		}
	}
	for fact, s := range m.gone {
		if now.Sub(s.at) < settled {
			continue
		}
		for _, row := range []string{fact, m.tried[fact].row, s.row} {
			if err := n.Store.forgetSent(ctx, row); err != nil {
				return m, err
			}
		}
		delete(m.sent, fact)
		delete(m.known, fact)
		delete(m.tried, fact)
		delete(m.gone, fact)
	}
	return m, nil
}

// silentFact is the fact of a computer that is not answering. When it was last
// heard moves each time it answers in between, so one already told stands.
func silentFact(e Entry, known map[string]bool) string {
	prefix := openPrefix + e.Kind + "|" + e.SubjectID + "|"
	for told := range known {
		if strings.HasPrefix(told, prefix) {
			return told
		}
	}
	return prefix + e.At.UTC().Format(time.RFC3339)
}

// overFact is the fact of a month over its limit. One already told stands for
// this one, unless the limit is lower now or the month comes to over a tenth
// more. What was told is read from the fact itself.
func overFact(e Entry, known map[string]bool) string {
	prefix := openPrefix + e.Kind + "|" + e.At.Format("2006-01") + "|" + e.Limit.GetCurrency() + "|"
	limit, due := e.Limit.GetMicros(), e.Due.GetMicros()
	for told := range known {
		rest, ok := strings.CutPrefix(told, prefix)
		var toldLimit, toldDue int64
		if _, err := fmt.Sscanf(rest, "%d|%d", &toldLimit, &toldDue); ok && err == nil && limit >= toldLimit && due*10 <= toldDue*11 {
			return told
		}
	}
	return fmt.Sprintf("%s%d|%d", prefix, limit, due)
}

var titles = map[string]string{
	StillCharging:   "is still charging",
	NeverStarted:    "never started",
	NotAnswering:    "is not answering",
	NothingWatching: "Rentals only end while this computer is on",
	KeyRefused:      "refused its key",
	OverLimit:       "This month is over your limit",
	FilesWaiting:    "has files waiting",
	FilesAtRisk:     "may lose its files",
	LeftoverFound:   "has something left over that still costs",
	Saving:          "could cost less",
	RoundMissed:     "got no computer",
	RoundsEnd:       "stops renting with the month",
	Ended:           "has ended",
}

// words says a fact plainly. Money and dates come from the entry's detail.
func words(e Entry) (title, body string) {
	phrase, known := titles[e.Kind]
	if !known {
		phrase = "needs you"
	}
	name := e.SubjectName
	if name == "" {
		name = e.ProviderName
	}
	switch {
	case e.Kind == NothingWatching || e.Kind == OverLimit || name == "":
		title = phrase
	default:
		title = name + " " + phrase
	}
	body = e.Detail
	if body == "" {
		body = "Open Compute Manager to see it."
	}
	return title, body
}
