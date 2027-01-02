package rental

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"compute-manager/internal/plain"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// A rental a person made keeps a copy of its files at every end, unless they
// switched it off. The copy is prepared as soon as the computer has joined, so
// it also leaves on time while this computer is off. The end time always wins.

const (
	// copyLeast is the least time kept free for the copy before the end.
	copyLeast = 10 * time.Minute
	// copyLook is how often a prepared copy is looked at.
	copyLook = 2 * time.Minute
	// copyAway is how long nobody looked when this computer was off.
	copyAway = 3 * copyLook
	// copySearch is how long files are looked for after a computer went while
	// this one was off.
	copySearch = 7 * 24 * time.Hour
	// copyKept is how long a copy stays.
	copyKept = 30 * 24 * time.Hour

	// FilesFolder is the folder whose files come home, as a person finds it on
	// a rented computer. Start-up makes it a link to agentFiles.
	FilesFolder = "~/Files"
	agentFiles  = "~/.local/state/vrooli-bridge-agent/files"

	riskLate    = "too_late"
	riskFailing = "failing"
	riskCannot  = "cannot"
)

// notCopied is everything people may expect in a copy and will not find.
var notCopied = []string{"home", "programs", "databases", "system", "added_disks"}

// Copying is the copy made before the end time.
type Copying struct {
	// Off means that a person does not want it.
	Off    bool   `json:"off,omitempty"`
	Folder string `json:"folder,omitempty"`
	// Key names the copy that is prepared or on its way, the Round-th here.
	Key   string `json:"key,omitempty"`
	Round int    `json:"round,omitempty"`
	// For is the end it was started for. Zero while it is only prepared.
	For        time.Time     `json:"for,omitzero"`
	Bytes      int64         `json:"bytes,omitempty"`
	MeasuredAt time.Time     `json:"measured_at,omitzero"`
	Takes      time.Duration `json:"takes,omitempty"`
	LookedAt   time.Time     `json:"looked_at,omitzero"`
	Failures   int           `json:"failures,omitempty"`
	Outlook    Outlook       `json:"outlook"`
	Risk       string        `json:"risk,omitempty"`
	Why        string        `json:"why,omitempty"`
	// Enough is an end that leaves the copy time. It stays the same while it
	// still does, so a person is told once.
	Enough time.Time `json:"enough,omitzero"`
	// Made is the last copy that was finished, and MadeFor the end it was for.
	Made    *Files    `json:"made,omitempty"`
	MadeAt  time.Time `json:"made_at,omitzero"`
	MadeFor time.Time `json:"made_for,omitzero"`
	// Until is when an end stops waiting for a copy nobody asked for by name.
	Until time.Time `json:"until,omitzero"`
	// After is when the computer went before it was clear where its files are.
	After time.Time `json:"after,omitzero"`
}

// room is the time kept free for the copy, with half as much to spare.
func (c *Copying) room() time.Duration { return max(copyLeast, c.Takes+c.Takes/2) }

// at notes what stands between the copy and the end time. That a copy failed
// is not taken back by finding nothing new: only safe does that. A try that
// fails does not lessen "cannot", or one trouble would be told twice.
func (c *Copying) at(risk, why string, now time.Time) {
	keep := c.Risk == riskFailing && risk == "" || c.Risk == riskCannot && risk == riskFailing
	if !keep {
		c.Risk, c.Why = risk, why
	}
	switch {
	case c.Risk != riskLate && c.Risk != riskFailing:
		c.Enough = time.Time{}
	case now.Add(c.Takes).After(c.Enough):
		c.Enough = now.Add(c.room() + 45*time.Minute).Truncate(15 * time.Minute)
	}
}

// safe takes every warning back: the files were read back somewhere else, or
// there is no copy left to wait for.
func (c *Copying) safe() { c.Risk, c.Why, c.Enough = "", "", time.Time{} }

func (r *Rental) copies() bool { return r.Purpose == ForPerson && !r.Copying.Off && r.MoveTo == "" }

func (r *Rental) copyAt() time.Time { return r.EndsAt.Add(-r.Copying.room()) }

func (r *Rental) rentalPlace() Place { return Place{"rental", r.ID} }
func (r *Rental) keptPlace() Place   { return Place{"kept", r.ID} }

func filesOf(made Copy) *Files {
	switch {
	case made.Empty && made.Home:
		return &Files{State: "copied", Place: "this computer"}
	case made.Empty:
		return &Files{State: "none"}
	}
	out := &Files{State: "copied", Place: made.Place, Bytes: made.Bytes, KeptUntil: made.KeptUntil}
	if made.Home {
		out.Reason, out.Code = whyHomeNotIncluded.Reason, whyHomeNotIncluded.Code
	}
	return out
}

// because says what is the matter with the files, and what caused that.
func (f *Files) because(why, cause Why) {
	f.Reason, f.Code, f.Cause = strings.TrimSpace(why.Reason+" "+cause.Reason), why.Code, cause.Code
}

// nothing says that a copy found nothing but folders that were home already,
// or no file at all.
func (f Files) nothing() bool { return f.Bytes == 0 && f.KeptUntil.IsZero() }

// takeFiles takes a copy as the answer to where the files are. One that found
// nothing leaves what is known of the tasks' own files as it is.
func (r *Rental) takeFiles(made Files) {
	if made.nothing() && rank(r.Files.State) >= rank(made.State) {
		return
	}
	r.Files = made
}

// keepCopy looks after the copy of a computer that is on. It reports whether
// the rental was saved.
func (e *Engine) keepCopy(ctx context.Context, r *Rental) (bool, error) {
	c, now := &r.Copying, e.now()
	if !r.copies() || r.Kept || e.Copier == nil {
		if c.Key == "" {
			return false, nil
		}
		e.dropCopy(ctx, r)
		return true, e.commit(ctx, r, change{})
	}
	if c.Made != nil && c.MadeFor.Equal(r.EndsAt) {
		return false, nil
	}
	if c.Key == "" {
		c.Round++
		c.Key, c.For, c.LookedAt, c.Failures = fmt.Sprintf("clock:%s:%d", r.runID(), c.Round), time.Time{}, time.Time{}, 0
	}
	if now.Before(r.copyAt()) && c.For.IsZero() {
		if now.Sub(c.LookedAt) < copyLook {
			return false, nil
		}
		e.prepareCopy(ctx, r)
		return true, e.commit(ctx, r, change{})
	}
	risk, why := c.Risk, c.Why
	if c.For.IsZero() {
		c.For = r.EndsAt
	}
	made, err := e.Copier.Copy(ctx, c.Key, r.rentalPlace(), r.keptPlace())
	switch {
	case made.Done && made.Verified:
		c.safe()
		c.Made, c.MadeAt, c.MadeFor = filesOf(made), now, c.For
		c.Key, c.For, c.Failures = "", time.Time{}, 0
		return true, e.commit(ctx, r, change{})
	case made.Away:
		c.safe()
	case err != nil:
		c.at(riskFailing, plain.Of(err, plain.Fault), now)
	case now.Add(made.Left).After(r.EndsAt):
		c.at(riskLate, "Copying them takes longer than it still runs.", now)
	default:
		c.at("", "", now)
	}
	if c.Risk == risk && c.Why == why && now.Sub(c.LookedAt) < copyLook {
		return false, nil
	}
	c.LookedAt = now
	return true, e.commit(ctx, r, change{})
}

// prepareCopy orders the copy for its time and measures it.
func (e *Engine) prepareCopy(ctx context.Context, r *Rental) {
	c, now := &r.Copying, e.now()
	c.LookedAt = now
	ready, err := e.Copier.Prepare(ctx, c.Key, r.rentalPlace(), r.keptPlace(), r.copyAt())
	if err == nil {
		if !ready.MeasuredAt.IsZero() {
			c.Bytes, c.Takes, c.MeasuredAt = ready.Bytes, ready.Takes, ready.MeasuredAt
		}
		c.Outlook, err = e.Copier.Outlook(ctx, r.Provider, c.Bytes)
	}
	switch {
	case err != nil:
		// One missed answer says little while there is time.
		if c.Failures++; c.Failures >= 3 || !now.Add(copyAway).Before(r.copyAt()) {
			c.at(riskFailing, plain.Of(err, plain.Fault), now)
		}
		return
	case c.Outlook.Cannot != "":
		c.at(riskCannot, c.Outlook.Cannot, now)
	case now.Add(c.Takes).After(r.EndsAt):
		c.at(riskLate, "Copying them takes longer than it still runs.", now)
	default:
		c.safe() // No copy was started yet: what failed before was ordering it.
	}
	c.Failures = 0
}

// dropCopy calls off a copy that is not needed any more.
func (e *Engine) dropCopy(ctx context.Context, r *Rental) {
	c := &r.Copying
	if c.Key != "" && e.Copier != nil {
		if err := e.Copier.Drop(ctx, c.Key); err != nil {
			slog.Warn("a copy was not called off", "rental", r.ID, "error", err)
		}
	}
	c.Key, c.For = "", time.Time{}
	c.safe()
}

// takeOver is the key of a copy that is made now. It is the prepared one, so
// nothing is measured or ordered twice, unless that has already left with
// older files.
func (e *Engine) takeOver(ctx context.Context, r *Rental) string {
	c := &r.Copying
	if c.Key == "" || !c.For.IsZero() && !c.For.Equal(r.EndingSince) {
		// Another copy takes its place, and nothing is safer for that.
		risk, why, enough := c.Risk, c.Why, c.Enough
		e.dropCopy(ctx, r)
		c.Risk, c.Why, c.Enough = risk, why, enough
		c.Round++
		c.Key = fmt.Sprintf("end:%s:%d", r.runID(), c.Round)
	}
	c.For = r.EndingSince
	return c.Key
}

// settleCopy says where the files are of a computer that goes now, whether
// its copy is done or not. What became of its tasks' own files is in r.Files
// already.
func (e *Engine) settleCopy(ctx context.Context, r *Rental) {
	c, now := &r.Copying, e.now()
	if c.Made != nil && c.MadeFor.Equal(r.EndsAt) && c.Key == "" {
		r.takeFiles(*c.Made)
		return
	}
	why := Why{Reason: c.Why}
	if c.Key != "" && e.Copier != nil {
		made, err := e.Copier.Copy(ctx, c.Key, r.rentalPlace(), r.keptPlace())
		switch {
		case made.Done && made.Verified:
			r.takeFiles(*filesOf(made))
			c.Key = ""
			c.safe()
			return
		case made.Away:
			// Whole, and off the computer. Only the last step is left.
			r.Files = Files{State: "waiting", Place: made.Place, Bytes: made.Bytes}
			c.After, c.LookedAt = now, now
			c.safe()
			return
		case !c.LookedAt.IsZero() && now.Sub(c.LookedAt) > copyAway && c.Outlook.Off.Where == "watcher":
			r.Files = Files{State: "waiting", Place: c.Outlook.Off.Place, Bytes: c.Bytes}
			r.Files.because(whyOnTheirWay.of(c.Outlook.Off.Place), Why{})
			c.After, c.LookedAt = now, now
			c.safe()
			return
		case err != nil:
			why = Why{Reason: plain.Of(err, plain.Fault)}
		}
	}
	switch {
	case r.MachineID == "":
		why = whyNeverJoined
	case r.EndedBy == ByOutside:
		why = whyEndedOutside
	case e.Copier == nil:
		why = whyNothingCopies
	case why.Reason == "":
		why = whyNotDoneInTime
	}
	switch tasks := r.Files.State; {
	case c.Made != nil && !c.Made.nothing():
		r.Files = *c.Made
		r.Files.because(whyOlderCopy.of(c.MadeAt.Local().Format("2 Jan, 15:04")), why)
		r.Files.MadeAt = c.MadeAt
	case tasks == "copied" || tasks == "waiting":
		r.Files.because(whyOnlyTaskFiles, why)
	default:
		r.Files = Files{State: "lost", Bytes: c.Bytes}
		r.Files.because(Why{Code: "lost"}, why)
	}
	e.dropCopy(ctx, r)
}

// followCopy goes on with a copy whose files left a computer that is gone.
func (e *Engine) followCopy(ctx context.Context, r *Rental) error {
	c, now := &r.Copying, e.now()
	if e.Copier == nil || now.Sub(c.LookedAt) < retryEvery {
		return nil
	}
	c.LookedAt = now
	made, err := e.Copier.Copy(ctx, c.Key, r.rentalPlace(), r.keptPlace())
	switch {
	case made.Done && made.Verified:
		r.Files, c.Key, c.After = *filesOf(made), "", time.Time{}
	case made.Away:
		c.After = now // They are there, so there is no hurry.
		r.Files = Files{State: r.Files.State, Place: made.Place, Bytes: r.Files.Bytes}
	case now.Sub(c.After) > copySearch:
		lost, cause := whyNeverArrived.of(r.Files.Place), Why{}
		if err != nil {
			cause = because(err)
		}
		r.Files = Files{State: "lost", Bytes: c.Bytes}
		r.Files.because(lost, cause)
		c.After = time.Time{}
		e.dropCopy(ctx, r)
	}
	return e.commit(ctx, r, change{})
}

// restIsCopied reports whether a computer whose tasks are done still holds
// files that have to be copied. It waits for those only as long as planned.
func (e *Engine) restIsCopied(ctx context.Context, r *Rental) bool {
	c := &r.Copying
	if !r.copies() || e.Copier == nil || r.Kept {
		return false
	}
	if c.Key == "" {
		if c.Made != nil && rank(r.Files.State) <= rank("copied") {
			r.takeFiles(*c.Made)
		}
		return false
	}
	if c.For.IsZero() {
		e.prepareCopy(ctx, r)
	}
	if c.MeasuredAt.IsZero() || c.Bytes == 0 || c.Risk == riskCannot {
		return false
	}
	c.Until = e.now().Add(c.room())
	return true
}

// ---- what a person sees ----

// foresee fills in what a review needs to say about the files.
func (e *Engine) foresee(ctx context.Context, p *proposal, r *Rental) {
	p.showsFiles = r.Purpose == ForPerson
	c, now := &r.Copying, e.now()
	if !r.copies() || e.Copier == nil {
		return
	}
	var err error
	if c.Outlook, err = e.Copier.Outlook(ctx, r.Provider, c.Bytes); err != nil {
		c.Outlook.Cannot = plain.Of(err, plain.Fault)
	}
	c.at("", "", now)
	switch {
	case c.Outlook.Cannot != "":
		c.at(riskCannot, c.Outlook.Cannot, now)
	case !r.end().IsZero() && now.Add(c.Takes).After(r.end()) && !r.CopyFirst:
		c.at(riskLate, "Copying them takes longer than it still runs.", now)
	}
}

// end is the end that counts once the watcher has it.
func (r *Rental) end() time.Time {
	if r.Pending != nil {
		return r.Pending.EndsAt
	}
	return r.EndsAt
}

// FilesPlan says what becomes of a computer's files as things stand, or nil
// when nothing ends or the rental is not a person's.
func (e *Engine) FilesPlan(r *Rental) *computersv1.FilesPlan {
	if r.Purpose != ForPerson || r.Then == thenPark || r.State == Parking || r.State == Parked || r.State.Over() {
		return nil
	}
	c := &r.Copying
	if r.State == StillCharging || r.State == Ending && !r.CopyFirst && !c.Off {
		return nil // It is over for the files. The receipt says how.
	}
	out := &computersv1.FilesPlan{What: "copy", Folders: r.folders(), LeftOut: notCopied, Place: c.Outlook.Place, KeptFor: durationpb.New(copyKept)}
	if !c.MeasuredAt.IsZero() {
		out.Bytes, out.MeasuredAt, out.Takes = &c.Bytes, timestamppb.New(c.MeasuredAt), durationpb.New(c.Takes)
	}
	if c.Off {
		out.What, out.Folders, out.Place, out.KeptFor = "erase", nil, "", nil
		return out
	}
	if off := c.Outlook.Off; off.Where != "" {
		out.WhileOff = &computersv1.FilesWhileOff{Where: off.Where, Place: off.Place, PerDay: off.PerDay, Reason: off.Why}
	}
	end := r.end()
	switch {
	case r.CopyFirst:
		out.StartsAt = timestamppb.New(r.EndingSince)
	case !end.IsZero():
		out.StartsAt = timestamppb.New(latest(end.Add(-c.room()), r.from()))
	}
	out.Risk, out.RiskDetail = c.Risk, c.Why
	if e.Copier == nil {
		out.Risk, out.RiskDetail = riskCannot, whyNothingCopies.Reason
	}
	switch out.Risk {
	case riskCannot:
		out.What = "lost"
	case riskLate, riskFailing:
		out.EnoughUntil = timestamppb.New(c.Enough)
	}
	return out
}

func (r *Rental) folders() []string {
	if r.Copying.Folder == "" {
		return []string{agentFiles}
	}
	return []string{r.Copying.Folder}
}
