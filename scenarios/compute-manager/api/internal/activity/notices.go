package activity

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"compute-manager/internal/plain"
)

// recentEnd bounds which ends are still news.
const recentEnd = 24 * time.Hour

// openPrefix marks facts that are forgotten once they stop being true, so that
// the same trouble coming back is told again.
const openPrefix = "open|"

// Notice is one message for one person.
type Notice struct {
	Recipient string
	// Key makes a repeated send of the same fact one notice.
	Key, Title, Body string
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
	sent, err := n.Store.sent(ctx)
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
		if e.Kind == OverLimit {
			fact = overFact(e, sent)
		}
		current[fact] = true
		wanted := settings.NeedsYou
		if e.Kind == Saving {
			wanted = settings.Savings
		}
		if wanted && !sent[fact] {
			due[fact] = e
		}
	}
	if settings.RentalEnded {
		ended, err := n.Store.Since(ctx, Ended, n.Store.now().Add(-recentEnd))
		if err != nil {
			return err
		}
		for _, e := range ended {
			if fact := Ended + "|" + e.ID; !sent[fact] {
				due[fact] = e
			}
		}
	}
	// A fact that could not be read may still be true, so nothing is forgotten
	// while any source is failing.
	if len(problems) == 0 {
		for fact := range sent {
			if strings.HasPrefix(fact, openPrefix) && !current[fact] {
				if err := n.Store.forgetSent(ctx, fact); err != nil {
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
		title, body := words(e)
		key := fmt.Sprintf("compute-%x", sha256.Sum256([]byte(settings.Recipient+"\x00"+fact)))
		if err := n.Sender.Send(ctx, Notice{Recipient: settings.Recipient, Key: key, Title: title, Body: body}); err != nil {
			failures = append(failures, err)
			continue
		}
		if err := n.Store.markSent(ctx, fact); err != nil {
			return err
		}
	}
	problem := ""
	if len(failures) > 0 {
		problem = "Notification Hub did not accept the last notice: " + plain.Of(failures[0], "it is not answering")
	}
	return errors.Join(append(failures, n.Store.setProblem(ctx, problem))...)
}

// overFact is the fact of a month over its limit. One already told stands for
// this one, unless the limit is lower now or the month comes to over a tenth
// more. What was told is read from the fact itself.
func overFact(e Entry, sent map[string]bool) string {
	prefix := openPrefix + e.Kind + "|" + e.At.Format("2006-01") + "|" + e.Limit.GetCurrency() + "|"
	limit, due := e.Limit.GetMicros(), e.Due.GetMicros()
	for told := range sent {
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
