package rental

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"compute-manager/internal/naming"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

func machineOf(o provider.Offer) naming.Machine {
	return naming.Machine{Cores: o.Cores, MemoryBytes: o.MemoryBytes, GPUName: o.GPUName, GPUMemoryBytes: o.GPUMemoryBytes}
}

// freeName numbers a name that another computer here already has: "8 cores,
// 16 GB 2". Only the name a size gives is numbered. A name someone chose stays.
func (e *Engine) freeName(ctx context.Context, name string) (string, error) {
	there, err := e.rentals(ctx, e.DB, `WHERE state NOT IN ('ended','never_started')`)
	if err != nil {
		return "", err
	}
	taken := make(map[string]bool, len(there))
	for _, r := range there {
		taken[r.Name] = true
	}
	free := name
	for n := 2; taken[free]; n++ {
		free = name + " " + strconv.Itoa(n)
	}
	return free, nil
}

// nameForTasks takes a name out of a rent that no person may have given. System
// Monitor suggests the task's title, which is its typed command when nobody
// named the task, and a command can hold a password. So the name only stands
// when every task is known and none is called by its command. A new task is not
// saved yet when its computer is reviewed, and then nobody can tell. Such a
// computer is called by its size, and nameByTask gives it the title later.
//
// It runs before anything of the change is kept, so every later step has the
// name the review showed.
func (e *Engine) nameForTasks(ctx context.Context, language string, rent *rentalv1.Rent) {
	tasks := rent.GetForTasks().GetTaskIds()
	if len(tasks) == 0 || rent.GetName() == "" {
		return
	}
	known := e.known(ctx, tasks)
	if len(known) == len(tasks) && !slices.ContainsFunc(known, func(t Task) bool { return t.Command != "" }) {
		return
	}
	rent.Name = computerForTasks
	providerID, region, size, err := splitOffer(rent.GetOfferId())
	if err != nil {
		return // The review says what is wrong with it.
	}
	if offer, err := e.findOffer(ctx, providerID, region, size, browseAge); err == nil {
		rent.Name = cmp.Or(naming.LanguageOf(language).Hardware(machineOf(offer)), rent.Name)
	}
}

// computerForTasks is for a size nobody can put in words.
const computerForTasks = "Computer for tasks"

// calledBySize says whether the name was made here, numbered or not.
func (r *Rental) calledBySize() bool {
	name, machine := r.Name, machineOf(r.Offer)
	if name == computerForTasks || naming.Given(name, machine) {
		return true
	}
	i := strings.LastIndexByte(name, ' ')
	if i < 0 {
		return false
	}
	_, err := strconv.Atoi(name[i+1:])
	return err == nil && naming.Given(name[:i], machine)
}

// nameByTask gives a computer the title of the task it was rented for, once
// System Monitor has saved the task and says that a person gave it. A name that
// somebody chose for the computer stays.
func (e *Engine) nameByTask(ctx context.Context) error {
	if e.Tasks == nil {
		return nil
	}
	all, err := e.rentals(ctx, e.DB, `WHERE state NOT IN ('ended','never_started')`)
	if err != nil {
		return err
	}
	for _, r := range all {
		if len(r.TaskIDs) != 1 || !r.calledBySize() {
			continue
		}
		known, err := e.Tasks.Get(ctx, r.TaskIDs)
		if err != nil {
			return nil // The next look asks again. Waiting for each one here would hold back the ends.
		}
		if title := personsTitle(known); title != "" {
			if err := e.renameBySize(ctx, r.ID, title); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) renameBySize(ctx context.Context, id, title string) error {
	defer e.lock(id)()
	r, err := e.load(ctx, e.DB, id)
	if err != nil || !r.calledBySize() {
		return err
	}
	r.Name = title
	if err := e.commit(ctx, r, change{}); !errors.Is(err, errChanged) {
		return err
	}
	return nil // Something else changed it first. The next look tries again.
}

func personsTitle(known []Task) string {
	if len(known) != 1 || known[0].Command != "" {
		return ""
	}
	return known[0].Title
}

// nameRounds calls these rents by their task in what a person reads. The kept
// change still has the name its computer was reviewed with.
func (e *Engine) nameRounds(ctx context.Context, rounds []*Operation) {
	titles := map[string]string{}
	for _, o := range rounds {
		rent := o.Change.GetRent()
		ids := rent.GetForTasks().GetTaskIds()
		if len(ids) != 1 {
			continue
		}
		title, asked := titles[ids[0]]
		if !asked {
			known := e.known(ctx, ids)
			if len(known) == 0 {
				return // Nobody answers, or the task is gone.
			}
			title = known[0].Title
			titles[ids[0]] = title
		}
		rent.Name = cmp.Or(title, rent.GetName())
	}
}

// spendLine is what an agent's spend is for, in one line a person reads before
// answering.
func spendLine(p *proposal) string {
	r := p.rentals[0]
	what := naming.English.Hardware(machineOf(r.Offer))
	if what == "" {
		what = r.Size
	} else {
		what += " (" + r.Size + ")"
	}
	return p.kind + " " + naming.Plain(what) + " in " + naming.English.Place(r.Region, r.Offer.RegionName) + " at " + r.Provider
}
