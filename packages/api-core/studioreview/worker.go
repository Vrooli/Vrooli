package studioreview

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/vrooli/api-core/hubsender"
	tr "github.com/vrooli/api-core/timerequests"
	"regexp"
	"sort"
	"strings"
	"time"
)

type planner interface {
	List(context.Context, int64) ([]tr.View, int64, error)
	Upsert(context.Context, tr.Request) (tr.View, error)
	Withdraw(context.Context, string) (tr.View, error)
}
type sender interface {
	Send(context.Context, hubsender.Notice) error
}
type worker struct {
	name, url string
	plan      planner
	hub       sender
	sent      string
}

// Start runs one serialized reconciliation loop per installation owner. Credentials
// are resolved by the caller's service authority, never by an incoming UI request.
func Start(ctx context.Context, app, name, url string, credential Credential, load Load) *Service {
	s := &Service{wake: make(chan struct{}, 1)}
	w := worker{name: name, url: url,
		plan: tr.NewClient(app, credential(tr.CredentialIdentity(app), tr.CredentialField)),
		hub:  hubsender.NewClient(app, credential(hubsender.CredentialIdentity(app), hubsender.CredentialField))}
	go func() {
		tick := time.NewTicker(5 * time.Minute)
		defer tick.Stop()
		for ctx.Err() == nil {
			c, cancel := context.WithTimeout(ctx, time.Minute)
			st := w.check(c, time.Now(), load)
			cancel()
			s.mu.Lock()
			s.status = st
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			case <-s.wake:
			}
		}
	}()
	return s
}

func (w *worker) check(ctx context.Context, now time.Time, load Load) Status {
	st := Status{State: "error", CheckedAt: now, Reminder: "off"}
	cfg, n, err := load(ctx)
	if err != nil || cfg.Validate() != nil || n < 0 {
		return st
	}
	st.Pending = n
	day := now.Format(time.DateOnly)
	requests := map[string]tr.Request{}
	if cfg.Enabled && n > 0 {
		// Spread the backlog across the requested number of visits; never
		// reserve more visits than pending items.
		count := min(cfg.Sessions, n)
		for i := 0; i < count; i++ {
			minutes := min(cfg.MaxMinutes, max(10, ((n+count-1-i)/count)*cfg.MinutesPerItem))
			id := fmt.Sprintf("review-%s-%d", day, i+1)
			start := 540 + i*180
			requests[id] = tr.Request{ExternalID: id, SourceRevision: fmt.Sprintf("v1-%d-%x", minutes, sha256.Sum256([]byte(w.url))),
				Title: "Review " + w.name, Kind: "studio_review", Minutes: minutes, OpenURL: w.url, EarliestDate: day, DueDate: day,
				Preferred: []tr.Window{{StartMinute: start, EndMinute: start + 180, Strength: 0.6}}}
		}
	}
	st.State = "idle"
	if !cfg.Enabled {
		st.State = "disabled"
	}
	reminds, notifyAt, err := w.sync(ctx, requests, &st)
	if err != nil {
		st.State = "unavailable"
	}
	if n == 0 {
		return st
	}
	if reminds {
		st.Reminder = "planner"
		return st
	}
	if !cfg.Notifications || st.State == tr.StateDeclined || st.State == tr.StateDone {
		return st
	}
	st.Reminder = "pending"
	if w.sent == day {
		st.Reminder = "sent"
		return st
	}
	if now.Hour()*60+now.Minute() < notifyAt || now.Hour() >= 18 {
		return st
	}
	// Stable terms make the Hub's daily idempotency key safe across restarts.
	err = w.hub.Send(ctx, hubsender.Notice{Title: w.name + " reviews", Body: "Your review queue is ready.", Urgency: "normal", SensitivityLabel: "private", IdempotencyKey: "studio-review-" + day, ContextURL: w.url})
	if err != nil {
		st.Reminder = "unavailable"
	} else {
		w.sent = day
		st.Reminder = "sent"
	}
	return st
}

var reviewID = regexp.MustCompile(`^review-[0-9]{4}-[0-9]{2}-[0-9]{2}-[1-3]$`)

func (w *worker) sync(ctx context.Context, want map[string]tr.Request, st *Status) (bool, int, error) {
	const morning = 600
	views, _, err := w.plan.List(ctx, 0)
	if err != nil {
		return false, morning, err
	}
	today := st.CheckedAt.Format(time.DateOnly)
	existing := map[string]tr.View{}
	for _, v := range views {
		if reviewID.MatchString(v.ExternalID) {
			existing[v.ExternalID] = v
		}
	}
	// A late booking or a visit moved by the owner still occupies its slot
	// tomorrow. Reuse it across midnight, including after process restarts.
	slots := make([]tr.Request, len(want))
	for i := range slots {
		id := fmt.Sprintf("review-%s-%d", today, i+1)
		r := want[id]
		if _, ok := existing[id]; !ok {
			for _, v := range views {
				if !reviewID.MatchString(v.ExternalID) || !strings.HasSuffix(v.ExternalID, id[len(id)-2:]) {
					continue
				}
				carry := v.DueDate == today && (v.State == tr.StateDone || v.State == tr.StateDeclined)
				for _, p := range v.Placements {
					carry = carry || p.LocalDate >= today
				}
				if carry {
					delete(want, id)
					r.ExternalID = v.ExternalID
					want[r.ExternalID] = r
					break
				}
			}
		}
		slots[i] = r
	}
	for id, v := range existing {
		if _, ok := want[id]; !ok && v.State != tr.StateWithdrawn && v.State != tr.StateDone && v.State != tr.StateDeclined {
			if _, err = w.plan.Withdraw(ctx, id); err != nil {
				return false, morning, err
			}
		}
	}
	reminds := false
	var times []string
	first := 1440
	for i, r := range slots {
		v, ok := existing[r.ExternalID]
		pinned := false
		for _, p := range v.Placements {
			pinned = pinned || p.Pinned
		}
		if !ok || v.State == tr.StateWithdrawn || (!pinned && v.State != tr.StateDone && v.State != tr.StateDeclined && v.SourceRevision != r.SourceRevision) {
			v, err = w.plan.Upsert(ctx, r)
			if err != nil {
				return reminds, morning, err
			}
		}
		if i == 0 {
			st.State = v.State
		} else if st.State != v.State {
			st.State = "partial"
		}
		for _, p := range v.Placements {
			st.Minutes += p.Minutes
			times = append(times, fmt.Sprintf("%s %02d:%02d (%d min)", p.LocalDate, p.StartMinute/60, p.StartMinute%60, p.Minutes))
			if p.LocalDate == today {
				first = min(first, p.StartMinute)
			}
		}
		reminds = reminds || v.PlannerReminds
	}
	sort.Strings(times)
	st.Schedule = strings.Join(times, " · ")
	// Prefer the first visit. Leave tomorrow's reminders until tomorrow.
	if len(times) == 0 {
		first = morning
	} else if first < 1440 {
		first = max(8*60, min(first-5, 17*60+50))
	}
	return reminds, first, nil
}
