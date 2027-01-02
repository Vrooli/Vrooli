package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/managedhost"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

// StaysOn reads whether the part that keeps apps running does run. With
// Managed it also owns the optional local managed host transition, with
// reviewed costs and controls. Without Managed it is read-only: turning off
// the full installation's supervisor would end the very program that answers.
type StaysOn struct {
	OnDemand bool
	Watching func(ctx context.Context) (bool, error)
	Managed  *managedhost.Service
}

func (r StaysOn) Read(ctx context.Context) (State, error) {
	if r.Managed != nil {
		status, err := r.Managed.Status(ctx)
		if err == nil && status.Supported {
			value := "stopped"
			switch status.State {
			case managedhost.StateRunning:
				value = "running"
			case managedhost.StateOnDemand, managedhost.StateReverted:
				value = "on_demand"
			}
			labels := WordsFor("stays-on").Labels
			return State{
				Value: value, Label: labels[value],
				Answers: []Answer{
					{Value: "running", Label: labels["running"], Detail: "Keeps selected always-on apps running in the background as you. The review explains the local owner and any one-time administrator approval; it does not pair or open network access."},
					{Value: "on_demand", Label: labels["on_demand"], Detail: "Runs apps only when you open them. Plain apps stay independent of background services, and saved data keeps its owner."},
				},
			}, nil
		}
		// Unsupported or unreadable managed host keeps the honest legacy
		// on-demand/read-only view instead of pretending a choice exists.
	}
	if r.OnDemand {
		return State{Value: "on_demand", Label: WordsFor("stays-on").Labels["on_demand"]}, nil
	}
	if r.Watching == nil {
		return State{}, ErrAbsent
	}
	watching, err := r.Watching(ctx)
	if err != nil {
		return State{}, err
	}
	value := "stopped"
	if watching {
		value = "running"
	}
	return State{Value: value, Label: WordsFor("stays-on").Labels[value]}, nil
}

// PlanChange returns the reviewed sentence and before value for changing the
// rule. It is read-only; managedhost.Review mutates no installation state.
func (r StaysOn) PlanChange(ctx context.Context, value string) (sentence, before, applyValue, blocked string, err error) {
	if r.Managed == nil {
		return "", "", "", "This computer only reports whether Vrooli stays on here.", nil
	}
	plan, err := r.Managed.Review(ctx, managedhost.Request{Desired: value})
	if err != nil {
		var unsupported *managedhost.Unsupported
		if errors.As(err, &unsupported) {
			return "", "", "", unsupported.Error(), nil
		}
		if errors.Is(err, managedhost.ErrStaleReview) {
			return "", "", "", err.Error(), nil
		}
		return "", "", "", err.Error(), nil
	}
	if !plan.Supported {
		if plan.Unsupported != nil {
			return "", "", "", plan.Unsupported.Error(), nil
		}
		return "", "", "", managedhost.ErrUnsupported.Error(), nil
	}
	before = "on_demand"
	if plan.CurrentState == managedhost.StateRunning {
		before = "running"
	}
	if plan.Action == managedhost.ActionNone {
		return "", before, "", "", nil
	}
	return plan.Sentence(), before, value + "@" + plan.ReviewSHA256, "", nil
}

// Set applies only the exact reviewed transition. The apply runner carries the
// original review digest inside the value (bound into the library plan digest
// as well), so selected apps, account, data owner or executable changes fail
// even when the visible sentence would read the same. It never re-reviews or
// self-approves a fresh digest.
func (r StaysOn) Set(ctx context.Context, value string) error {
	if r.Managed == nil {
		return errors.New("this computer cannot change whether Vrooli stays on")
	}
	desired, digest, ok := strings.Cut(value, "@")
	if !ok || desired == "" || len(digest) != 64 {
		return errors.New("the reviewed stays-on choice is missing its review identity; review the setting again")
	}
	_, err := r.Managed.Confirm(ctx, managedhost.ConfirmRequest{
		Request: managedhost.Request{Desired: desired}, ReviewSHA256: digest,
	})
	return err
}

// Clock is the shared clock, as far as a rule needs it.
type Clock interface {
	Jobs(ctx context.Context) ([]controlplane.JobStatus, error)
	SaveJob(ctx context.Context, id string, job controlplane.Job) error
	RemoveJob(ctx context.Context, id string) error
}

// Updates is a job on the shared clock.
type Updates struct{ Clock Clock }

// Read says when the job runs. A time that was set somewhere else is an answer
// too, so nobody loses it by looking.
func (r Updates) Read(ctx context.Context) (State, error) {
	if r.Clock == nil {
		return State{}, ErrAbsent
	}
	words := WordsFor("updates")
	jobs, err := r.Clock.Jobs(ctx)
	if err != nil {
		return State{}, err
	}
	state := State{}
	for _, choice := range words.Choices {
		state.Answers = append(state.Answers, Answer{Value: choice.Value, Label: choice.Label, Detail: choice.Detail, Said: choice.Said})
	}
	at := slices.IndexFunc(jobs, func(job controlplane.JobStatus) bool { return job.ID == words.Job.ID && job.Job.On })
	for _, choice := range words.Choices {
		if (at < 0 && choice.At == "") || (at >= 0 && choice.At == jobs[at].Job.Schedule.At && sameDays(choice.Days, jobs[at].Job.Schedule.Days)) {
			state.Value, state.Label = choice.Value, choice.Label
			return state, nil
		}
	}
	if at < 0 {
		return State{}, errors.New("no answer stands for a clock without this job")
	}
	schedule := jobs[at].Job.Schedule
	state.Value, state.Label = schedule.At+" "+strings.Join(schedule.Days, ","), When(schedule)
	state.Answers = append(state.Answers, Answer{Value: state.Value, Label: state.Label})
	return state, nil
}

func (r Updates) Set(ctx context.Context, value string) error {
	words := WordsFor("updates")
	schedule, on, err := scheduleFor(words.Choices, value)
	if err != nil {
		return err
	}
	if !on {
		err := r.Clock.RemoveJob(ctx, words.Job.ID)
		if errors.Is(err, controlplane.ErrNotFound) {
			return nil
		}
		return err
	}
	return r.Clock.SaveJob(ctx, words.Job.ID, controlplane.Job{Title: words.Job.Title, App: words.Job.App, Command: words.Job.Command, Schedule: schedule, On: true})
}

func scheduleFor(choices []ClockChoice, value string) (operatorstate.ClockTimes, bool, error) {
	for _, choice := range choices {
		if choice.Value == value {
			return operatorstate.ClockTimes{At: choice.At, Days: choice.Days}, choice.At != "", nil
		}
	}
	at, days, found := strings.Cut(value, " ")
	schedule := operatorstate.ClockTimes{At: at}
	if days != "" {
		schedule.Days = strings.Split(days, ",")
	}
	if !found || schedule.Validate() != nil {
		return schedule, false, fmt.Errorf("%q is not a time for updates", value)
	}
	return schedule, true, nil
}

func sameDays(a, b []string) bool {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	return slices.Equal(a, b)
}

var dayNames = []struct{ id, name string }{{"mon", "Monday"}, {"tue", "Tuesday"}, {"wed", "Wednesday"}, {"thu", "Thursday"}, {"fri", "Friday"}, {"sat", "Saturday"}, {"sun", "Sunday"}}

// When says a time on the clock in words.
func When(schedule operatorstate.ClockTimes) string {
	days := schedule.Days
	switch {
	case len(days) == 0 || len(days) == 7:
		return "every day at " + schedule.At
	case sameDays(days, []string{"mon", "tue", "wed", "thu", "fri"}):
		return "every weekday at " + schedule.At
	}
	var names []string
	for _, day := range dayNames {
		if slices.Contains(days, day.id) {
			names = append(names, day.name+"s")
		}
	}
	return "on " + joined(names) + " at " + schedule.At
}

func joined(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Trust reads who this computer is for. It follows from how Vrooli was installed
// and is changed there.
type Trust struct {
	Posture func(ctx context.Context) (string, error)
}

func (r Trust) Read(ctx context.Context) (State, error) {
	if r.Posture == nil {
		return State{}, ErrAbsent
	}
	posture, err := r.Posture(ctx)
	if err != nil {
		return State{}, err
	}
	label := WordsFor("trust").Labels[posture]
	if label == "" {
		return State{}, ErrAbsent
	}
	return State{Value: posture, Label: label}, nil
}

// Setting is a rule that is one stored word of its owner. The choices are data.
type Setting struct {
	Rule  string
	Value func(ctx context.Context) (string, error)
	Store func(ctx context.Context, value string) error
}

func (r Setting) Read(ctx context.Context) (State, error) {
	if r.Value == nil {
		return State{}, ErrAbsent
	}
	value, err := r.Value(ctx)
	if err != nil {
		return State{}, err
	}
	state := State{Value: value}
	words := WordsFor(r.Rule)
	for _, choice := range words.Choices {
		state.Answers = append(state.Answers, Answer{Value: choice.Value, Label: choice.Label, Detail: choice.Detail, Said: choice.Said})
		if choice.Value == value {
			state.Label = choice.Label
		}
	}
	// A temporary state can be described without being a lasting answer.
	// It cannot be exported or restored by writing a permanent setting.
	if state.Label == "" && value != "unknown" && words.Labels[value] != "" {
		state.Value, state.Label = "", words.Labels[value]
	}
	if state.Label == "" {
		return State{}, fmt.Errorf("no answer of %s stands for %q", r.Rule, value)
	}
	return state, nil
}

func (r Setting) Set(ctx context.Context, value string) error { return r.Store(ctx, value) }

// owner is the answer when nobody was named: the hub then tells the owner.
const owner = "owner"

// Alerts names the person who is told.
type Alerts struct {
	// Recipient returns the stored name, empty when nobody was named.
	Recipient func(ctx context.Context) (string, error)
	Store     func(ctx context.Context, recipient string) error
	// Person returns who is asking, empty when it is not a person.
	Person func(ctx context.Context) string
}

func (r Alerts) Read(ctx context.Context) (State, error) {
	if r.Recipient == nil {
		return State{}, ErrAbsent
	}
	recipient, err := r.Recipient(ctx)
	if err != nil {
		return State{}, err
	}
	words := WordsFor("alerts")
	person := r.Person(ctx)
	blocked := ""
	if person == "" {
		blocked = "Only a person who is signed in can change who gets the alerts."
	}
	answers := []Answer{{Value: owner, Label: words.Labels[owner], Detail: "Nobody else was named.", Blocked: blocked}}
	// A person at another computer is nobody here whom alerts could reach.
	if strings.HasPrefix(person, nodecaller.FromPerson) {
		person = ""
	}
	for _, name := range slices.Compact([]string{person, recipient}) {
		if name == "" {
			continue
		}
		label := name
		if name == person {
			label = words.Labels["me"]
		}
		answers = append(answers, Answer{Value: name, Label: label, Said: name, Blocked: blocked})
	}
	value := recipient
	if value == "" {
		value = owner
	}
	at := slices.IndexFunc(answers, func(answer Answer) bool { return answer.Value == value })
	return State{Value: value, Label: answers[at].Label, Answers: answers}, nil
}

func (r Alerts) Set(ctx context.Context, value string) error {
	if value == owner {
		value = ""
	}
	return r.Store(ctx, value)
}

// QuietTime is one stretch in which nothing rings. Weekday 0 is Sunday.
type QuietTime struct {
	Weekday    int
	Start, End string
}

// Quiet reads the quiet hours from the app that keeps them.
type Quiet struct {
	Times func(ctx context.Context) ([]QuietTime, error)
	// Page returns the address of a page of another app.
	Page func(ctx context.Context, app, path string) string
}

func (r Quiet) Read(ctx context.Context) (State, error) {
	if r.Times == nil {
		return State{}, ErrAbsent
	}
	times, err := r.Times(ctx)
	if err != nil {
		return State{}, err
	}
	words := WordsFor("quiet")
	state := State{Value: "never", Label: words.Labels["none"], Href: r.Page(ctx, words.Owner, words.Path)}
	if len(times) == 0 {
		return state, nil
	}
	first := times[0]
	days := map[int]bool{}
	for _, time := range times {
		days[time.Weekday] = true
		if time.Start != first.Start || time.End != first.End {
			state.Value, state.Label = "some", fill(words.Labels["some"], "when", "in my quiet hours")
			return state, nil
		}
	}
	state.Value = first.Start + "-" + first.End
	when := "from " + first.Start + " to " + first.End
	if len(days) < 7 {
		when += " on some days"
	}
	state.Label = fill(words.Labels["some"], "when", when)
	return state, nil
}

// Copy reads where the copies go from the app that makes them.
type Copy struct {
	Copies Copies
	Page   func(ctx context.Context, app, path string) string
}

func (r Copy) Read(ctx context.Context) (State, error) {
	if r.Copies == nil {
		return State{}, ErrAbsent
	}
	plans, err := r.Copies.Plans(ctx)
	if err != nil {
		return State{}, err
	}
	words := WordsFor("copy")
	state := State{Value: "none", Label: words.Labels["none"], Href: r.Page(ctx, words.Owner, words.Path)}
	if places := placesOf(plans); len(places) > 0 {
		state.Value, state.Label = strings.Join(places, ","), fill(words.Labels["some"], "where", joined(places))
	}
	return state, nil
}

// Work says which coding agent does the jobs.
type Work struct {
	// Role returns the way of working that is set. The app keeps it for a person who
	// is signed in there, so it is changed there and not by us.
	Role    func(ctx context.Context, profile string) (string, error)
	Helpers func(ctx context.Context) []Helper
	// Page returns the address of a page of another app.
	Page func(ctx context.Context, app, path string) string
}

func (r Work) Read(ctx context.Context) (State, error) {
	if r.Role == nil {
		return State{}, ErrAbsent
	}
	words := WordsFor("work")
	role, err := r.Role(ctx, words.Profile)
	if err != nil {
		return State{}, err
	}
	shown := func(value, label string) (State, error) {
		return State{Value: value, Label: label, Href: r.Page(ctx, words.Owner, words.Path)}, nil
	}
	helpers := r.Helpers(ctx)
	for _, helper := range helpers {
		if helper.Role != role {
			continue
		}
		if !helper.Here {
			return shown(helper.ID, words.Labels["gone"])
		}
		if helper.Missing != "" {
			return shown(helper.ID, fill(words.Labels["unavailable"], "agent", helper.Name))
		}
		return shown(helper.ID, helper.Name)
	}
	// An agent that is installed but cannot work is not an available default.
	if slices.ContainsFunc(helpers, func(helper Helper) bool { return helper.Here && helper.Missing == "" }) {
		return shown("any", words.Labels["any"])
	}
	return State{}, ErrAbsent
}
