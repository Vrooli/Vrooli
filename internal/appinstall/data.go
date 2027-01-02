package appinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
)

const (
	// roomLeft is what the disk keeps free after an app's data was copied.
	roomLeft = 1 << 30
)

func (a *Apps) dataOf(app string) appdata.Store {
	if a.bundled {
		return appdata.OpenDesktop(a.home, a.appsRoot, app, a.key)
	}
	return appdata.Open(a.home, a.appsRoot, app)
}

// planData looks at the data that another release is going to use, and decides
// whether there is room to keep it. target is the release that will use it.
func (a *Apps) planData(ctx context.Context, plan *Plan, v view, target *Release, usable func(appdata.Copy) bool) (appdata.Look, error) {
	look, err := v.folder.data.Look(ctx)
	if err != nil {
		return look, fmt.Errorf("look at what was made with %s: %w", v.ID, err)
	}
	data := &DataPlan{Bytes: look.Bytes}
	copies, err := v.copies(plan.Wish)
	if err != nil {
		return look, err
	}
	for _, kept := range copies {
		if usable != nil && usable(kept) || kept.Mine() && target != nil && canRead(target, kept) {
			data.Copies = append(data.Copies, dataCopy(v.folder.data, kept))
		}
	}
	wanted, err := data.wanted(plan.Wish.DataCopy)
	if err != nil {
		return look, err
	}
	data.Kept, err = a.spaceFor(ctx, plan, look, wanted)
	if err != nil {
		return look, err
	}
	plan.Data = data
	return look, nil
}

// copies are the kept copies as they are once the wish begins. An earlier change
// that is still on record could not be taken back. A removal then leaves the
// person the copy from before it, and has to say so before the yes.
func (v view) copies(wish Wish) ([]appdata.Copy, error) {
	copies, err := v.folder.data.Copies()
	if err != nil || !wish.onlyRemoves() {
		return copies, err
	}
	try, found, err := v.folder.data.ReadTry()
	for i := range copies {
		if found && copies[i].ID() == try.Before && !copies[i].Mine() {
			copies[i].Why = appdata.WhyCutOff
		}
	}
	return copies, err
}

// canRead reports whether a release can use what another one left: its own, and
// what an earlier one left.
func canRead(target *Release, kept appdata.Copy) bool {
	return kept.Release == target.ID || kept.Release == "" || !kept.ReleasedAt.IsZero() && !kept.ReleasedAt.After(target.ReleasedAt)
}

func dataCopy(store appdata.Store, kept appdata.Copy) DataCopy {
	return DataCopy{ID: kept.ID(), Release: kept.Release, KeptAt: kept.KeptAt, Bytes: kept.Bytes, Why: kept.Why, Folder: store.Folder(kept), Mine: kept.Mine()}
}

// wanted is the copy that the wish names. The zero copy means none was named.
func (d *DataPlan) wanted(id string) (DataCopy, error) {
	if id == "" {
		return DataCopy{}, nil
	}
	for _, kept := range d.Copies {
		if kept.ID == id {
			return kept, nil
		}
	}
	return DataCopy{}, fmt.Errorf("%q is not a copy that can be used here", id)
}

// sayCopy adds what a person has to know before saying yes to another release.
// Without room for a copy there is no plan, unless the person wants to go on.
func (a *Apps) sayCopy(plan *Plan, v view, look appdata.Look) error {
	back := "you get back the one you have now"
	if v.Origin == "" {
		back = "it is not added"
	}
	switch {
	case plan.Wish.DataCopy != "":
		plan.say("If the app fails to start, Vrooli will try to restore your current app data.")
	case look.Nothing:
	case plan.Data.Kept && v.Origin == "":
		plan.say("Vrooli makes a temporary recovery copy before " + v.title() + " uses your saved data.")
	case plan.Data.Kept:
		plan.say("Vrooli copies your app data first. If the app fails to start, Vrooli will try to restore that copy.")
	case a.bundled:
		plan.Blocked = "There is not enough room to keep a recovery copy of your data. Free space and try again."
		return nil
	case plan.Wish.WithoutCopy:
		plan.say(fmt.Sprintf("There is not enough room to copy what you made with it. If this does not work, %s, but what you made may be changed and cannot be put back.", back))
	default:
		plan.Blocked = fmt.Sprintf("There is not enough room to copy what you made with %s first, so it could not be put back if this goes wrong. Make some room, or say that you want to go on without a copy.", v.title())
		plan.Allow = AllowWithoutCopy
		return nil
	}
	if len(look.Outside) > 0 {
		plan.say(fmt.Sprintf("Links in it lead to %s. What is there is not in that copy and is not put back.", some(look.Outside)))
	}
	if v.Origin == "" {
		return nil
	}
	engines, err := a.engines(v)
	if err != nil || len(engines) == 0 {
		return err
	}
	plan.say(fmt.Sprintf("What it keeps in %s is not copied and is not put back.", strings.Join(engines, " and ")))
	return nil
}

// some names the first few.
func some(names []string) string {
	const most = 3
	if len(names) <= most {
		return strings.Join(names, " and ")
	}
	return fmt.Sprintf("%s and %d more places", strings.Join(names[:most], ", "), len(names)-most)
}

// list names all of them in one sentence.
func list(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// engines names the shared services that hold data for the app. Those are not
// in the app's own folders.
func (a *Apps) engines(v view) ([]string, error) {
	raw, err := readSmall(filepath.Join(v.location.Path, ".vrooli", "service.json"))
	if err != nil {
		return nil, err
	}
	var service struct {
		Dependencies scenario.Dependencies `json:"dependencies"`
	}
	if err := json.Unmarshal(raw, &service); err != nil {
		return nil, err
	}
	var names []string
	for id, dependency := range service.Dependencies.Resources {
		if !dependency.Enabled {
			continue
		}
		dir, err := a.contract.ResourceRoot(a.root, id)
		if err != nil {
			continue
		}
		var engine struct {
			DisplayName string             `json:"display_name"`
			Job         manifest.EngineJob `json:"job"`
		}
		// An engine that is not here holds nothing.
		switch err := readJSON(filepath.Join(dir, "resource.json"), &engine); {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return nil, err
		case engine.Job == manifest.EngineJobStore:
			names = append(names, engine.DisplayName)
		}
	}
	slices.Sort(names)
	return names, nil
}

// startCurrent starts the copy that the pointer names.
func (a *Apps) startCurrent(ctx context.Context, app string) error {
	location, err := a.contract.LocateApp(a.root, a.home, app)
	if err != nil {
		return err
	}
	if location.Origin == repocontract.AppBundled {
		if err := a.dataOf(app).CarryOut(ctx, location.Path); err != nil {
			return err
		}
	}
	return a.runtime.Start(ctx, app, "")
}

func (p *Plan) say(sentence string) { p.Sentences = append(p.Sentences, sentence) }

// Size is an amount as a person says it, never more precise than needed. The
// screens have the same rule: size in scenarios/vrooli-onboarding/ui/src/lib/words.ts.
func Size(bytes uint64) string {
	const mb, gb = 1 << 20, 1 << 30
	n := float64(bytes)
	switch {
	case n >= 10*gb:
		return fmt.Sprintf("%.0f GB", math.Floor(n/gb+0.5))
	case n >= gb:
		return strings.Replace(fmt.Sprintf("%.1f GB", math.Round(n/gb*10)/10), ".0 ", " ", 1)
	case n < mb:
		return "less than 1 MB"
	case n < 10*mb:
		return fmt.Sprintf("%.0f MB", math.Floor(n/mb+0.5))
	}
	// From 10 MB on to the nearest 5.
	if whole := math.Floor(n/mb/5+0.5) * 5; whole < 1024 {
		return fmt.Sprintf("%.0f MB", whole)
	}
	return "1 GB"
}

func at(moment time.Time) string { return moment.Local().Format("2 January 2006, 15:04") }

func day(moment time.Time) string { return moment.Format("2 January 2006") }

func files(count int) string {
	if count == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", count)
}
