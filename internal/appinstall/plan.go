package appinstall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/applist"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
)

// Plan implements Operator.
func (a *Apps) Plan(ctx context.Context, wish Wish) (Plan, error) {
	plan, _, err := a.plan(ctx, wish, "")
	return plan, err
}

func (a *Apps) plan(ctx context.Context, wish Wish, approved string) (Plan, view, error) {
	if !repocontract.IsScenarioSlug(wish.App) {
		return Plan{}, view{}, fmt.Errorf("%q is not the id of an app", wish.App)
	}
	if a.runtime == nil {
		return Plan{}, view{}, errNoRuntime
	}
	if err := wish.check(); err != nil {
		return Plan{}, view{}, err
	}
	owner, owned, err := a.dataOf(wish.App).Ownership()
	if err != nil {
		return Plan{}, view{}, err
	}
	kept, err := a.site.Kept()
	if err != nil {
		if wish.Source == "" {
			return Plan{}, view{}, err
		}
		// A local file or HTTPS link brings its own signed entry, so a damaged
		// site cache must not block planning it offline.
		kept = applist.Status{}
	}
	v, err := a.look(ctx, wish.App, kept.List)
	if err != nil {
		return Plan{}, view{}, err
	}
	v.folder.owner = owner
	v.listGood = kept.Reachable && kept.RefusedReason == ""
	if a.bundled && v.Offered != nil && (wish.Action == ActionAdd || wish.Action == ActionUpdate) {
		v.listGood = kept.Fresh && (v.Offered.Included || v.listGood)
	}
	removesMine := wish.Action == ActionRemove && (v.ChangedFileCount > 0 || len(v.SetAside) > 0)
	plan := Plan{Wish: wish, From: v.Installed, NeedsPerson: wish.needsPerson() || removesMine}
	var errSource error
	if wish.Source != "" && (wish.Action == ActionAdd || wish.Action == ActionUpdate) {
		errSource = a.configureSource(ctx, &v, wish)
	}
	switch {
	case errSource != nil:
		err = errSource
	case wish.Action == ActionAdd:
		err = a.planAdd(ctx, &plan, &v)
	case wish.Action == ActionUpdate:
		err = a.planUpdate(ctx, &plan, &v)
	case wish.Action == ActionGoBack:
		err = a.planGoBack(ctx, &plan, v)
	case wish.Action == ActionRemove:
		switch {
		case wish.Release != "":
			err = planRemoveAside(&plan, v)
		case wish.DeleteCopy != "":
			err = planDeleteCopy(&plan, v)
		default:
			err = a.planRemove(ctx, &plan, v)
		}
	case wish.Action == ActionReset:
		err = a.planReset(ctx, &plan, v)
	}
	if err == nil && plan.Blocked == "" && a.bundled && owned &&
		(plan.To != nil && plan.To.Publisher != owner.Publisher || plan.From != nil && plan.From.Publisher != owner.Publisher) {
		plan.Blocked = "The saved data belongs to a different publisher. This app cannot use it."
	}
	if err == nil && plan.Blocked == "" && wish.Action != ActionRemove {
		plan.Blocked, err = a.runtime.Refusal(ctx, wish.App)
	}
	var needs []Need
	if err == nil && plan.Blocked == "" && plan.To != nil {
		needs, err = a.needs(ctx, &plan, &v)
	}
	var refused appdata.Refusal
	if errors.As(err, &refused) {
		plan.Blocked, err = refused.Error(), nil
	}
	if err != nil {
		return Plan{}, view{}, err
	}
	if plan.Blocked != "" {
		plan.To, plan.Sentences, plan.Data = nil, nil, nil
	} else if wish.Action == ActionRemove {
		plan.removal, err = v.reviewRemoval(ctx, wish)
		if err != nil {
			return Plan{}, view{}, err
		}
	}
	if plan.Digest, err = digestOf(plan, v, approved); err != nil {
		return Plan{}, view{}, err
	}
	// Downloads have their own part of the digest. Their display text can
	// change if another app in the same batch has already brought a tool.
	if plan.Blocked == "" {
		plan.sayNeeds(needs)
	}
	return plan, v, nil
}

// needs is what the release needs beside it and this computer lacks. When Vrooli
// cannot bring all of it, there is no plan.
func (a *Apps) needs(ctx context.Context, plan *Plan, v *view) ([]Need, error) {
	entry, err := a.packageEntry(ctx, plan.To.ID, v)
	if err != nil {
		return nil, err
	}
	needs, err := a.runtime.Missing(ctx, entry.Manifest)
	var lacking []string
	for _, need := range needs {
		if need.Required && !need.Brought {
			lacking = append(lacking, need.Name)
		} else if need.Required {
			v.downloads = append(v.downloads, need)
		}
	}
	if len(lacking) > 0 {
		plan.Blocked = fmt.Sprintf("It needs %s, which this computer does not have and Vrooli cannot bring. Install that first, then try again.", list(lacking))
	}
	return needs, err
}

// pricePackage uses the same signed entry for review, space admission and
// acquisition. Even an included or previously installed archive must match
// today's offer. A private test catalog is never a download authority.
func (a *Apps) pricePackage(ctx context.Context, plan *Plan, v *view) error {
	if a.bundled && v.source == nil {
		switch {
		case !v.listGood:
			return appdata.Refusal("An up-to-date verified app list is required to install this release.")
		case v.Price != PriceIncluded:
			return appdata.Refusal("This release requires a separate entitlement.")
		case v.Offered.Included && !v.Offered.Qualified:
			return appdata.Refusal("This package has not passed a startup check on this system.")
		case !v.Offered.Included && a.catalog.Private:
			return appdata.Refusal("This private build cannot download an app.")
		}
	}
	if v.source != nil && a.bundled && !a.sourceQualified(v.source.signed.Entry) {
		return appdata.Refusal("This package does not carry a signed startup check for this system.")
	}
	entry, err := a.packageEntry(ctx, v.Offered.ID, v)
	if err != nil {
		return err
	}
	to := *v.Offered
	if a.bundled {
		to.Qualified = a.qualified(entry)
	}
	to.ArchiveBytes = uint64(entry.Size)
	to.ExpandedBytes = uint64(entry.ExpandedBytes)
	to.Entries = uint64(entry.Entries)
	to.Reused = v.folder.has(to.ID)
	if to.Included || to.Reused {
		to.DownloadBytes = 0
	}
	plan.To = &to
	return nil
}

func (a *Apps) sourceQualified(entry component.Entry) bool {
	if a.catalog.Included(entry.SHA256) {
		return a.catalog.Qualified(entry.SHA256)
	}
	return entry.HasDesktopProof()
}

// packageEntry reads a signed description only once per plan.
func (a *Apps) packageEntry(ctx context.Context, id string, v *view) (component.Entry, error) {
	var entry component.Entry
	if v.signed != nil {
		entry = v.signed.Entry
	} else if v.folder.has(id) {
		release, err := v.folder.release(id)
		if err != nil {
			return entry, err
		}
		entry = release.entry
	} else {
		signed, err := a.fetchEntry(ctx, *v)
		if err != nil {
			return entry, err
		}
		v.signed = &signed
		entry = signed.Entry
	}
	// A list offer must match the list's own package. An explicit source brings
	// its own signed entry, checked against the key, proof and provenance.
	if v.source == nil && v.Offered != nil && v.Offered.ID == id && v.listed != nil && v.offered != nil {
		if err := offers.MatchesEntry(v.listed, v.offered, entry); err != nil {
			return entry, &DetailError{Sentence: "The copy here does not match the one on the list. Refresh the list and try again.", Detail: err}
		}
	}
	if a.bundled && !a.qualified(entry) {
		return entry, appdata.Refusal("This release does not carry a signed startup check for this system.")
	}
	if entry.OS != a.os || entry.Arch != a.arch || (entry.Desktop != nil) != a.bundled {
		return entry, appdata.Refusal("This package requires a different system or runtime.")
	}
	return entry, nil
}

// A negative indication in the selected catalog always stops this
// version. Older installed packages retain their signed proof offline.
func (a *Apps) qualified(e component.Entry) bool {
	if a.catalog.Included(e.SHA256) {
		return a.catalog.Qualified(e.SHA256)
	}
	return e.HasDesktopProof()
}

func (p *Plan) sayNeeds(needs []Need) {
	var without []string
	for _, need := range needs {
		if !need.Required {
			without = append(without, need.Name)
			continue
		}
		size := ""
		if need.Bytes > 0 {
			size = ", " + Size(need.Bytes)
		}
		p.say(fmt.Sprintf("Also gets %s%s, %s.", need.Name, size, need.For))
	}
	if len(without) > 0 {
		p.say(fmt.Sprintf("A part of it uses %s, which this computer does not have. Everything else works without.", list(without)))
	}
}

// check refuses a wish that says more than its action can do.
func (w Wish) check() error {
	allowed := map[Action]Wish{
		ActionAdd:    {Source: w.Source, WithoutCopy: w.WithoutCopy, TryAgain: w.TryAgain},
		ActionUpdate: {Source: w.Source, SetMineAside: w.SetMineAside, WithoutCopy: w.WithoutCopy, TryAgain: w.TryAgain},
		ActionGoBack: {Release: w.Release, DataCopy: w.DataCopy, WithoutCopy: w.WithoutCopy},
		ActionRemove: {DeleteData: w.DeleteData, Release: w.Release, DataCopy: w.DataCopy, DeleteCopy: w.DeleteCopy},
		ActionReset:  {DeleteData: w.DeleteData},
	}
	most, known := allowed[w.Action]
	if !known {
		return fmt.Errorf("%q is not something that can be done to an app", w.Action)
	}
	most.Action, most.App = w.Action, w.App
	if w != most {
		return fmt.Errorf("%q does not go with everything that was asked for", w.Action)
	}
	if w.Release != "" && !repocontract.IsAppRelease(w.Release) || strings.HasPrefix(w.DataCopy, "-") || strings.HasPrefix(w.DeleteCopy, "-") {
		return errors.New("that is not the name of a copy")
	}
	if w.Action == ActionGoBack && w.WithoutCopy && w.DataCopy != "" {
		return errors.New("what you have now is always kept when an older copy takes its place")
	}
	if w.Action == ActionRemove {
		asked := 0
		for _, one := range []bool{w.DeleteData, w.DataCopy != "", w.Release != "", w.DeleteCopy != ""} {
			if one {
				asked++
			}
		}
		if asked > 1 {
			return errors.New("one of these at a time: delete the data, use an older copy of it, delete one copy of it, or delete one changed copy of the app")
		}
	}
	return nil
}

// digestOf covers what the plan says and what it was decided from. How much
// data there is does not count: a running app changes that all the time.
func digestOf(plan Plan, v view, approved string) (string, error) {
	plan.Digest = ""
	// Recheck free space on apply. Routine allocation changes on a drive do
	// not change the agreed effects unless admission or recovery changes.
	plan.Space = slices.Clone(plan.Space)
	for i := range plan.Space {
		plan.Space[i].FreeBytes = 0
	}
	if plan.Data != nil {
		data := *plan.Data
		data.Bytes, plan.Data = 0, &data
	}
	encoded, err := json.Marshal(struct {
		Plan              Plan
		Origin            repocontract.AppOrigin
		Path              string
		InstallDir        string
		Authority         [32]byte
		Owner             appdata.DesktopOwner
		Package           string
		Changed           []string
		SourceKind        SourceKind
		SourceFingerprint string
		SourceSignedEntry string
		Removal           *appdata.Removal `json:",omitempty"`
	}{plan, v.Origin, v.location.Path, v.folder.dir, sha256.Sum256(v.folder.key), v.folder.owner, v.offered.GetSha256(), v.changed,
		sourceKindOf(v), sourceFingerprintOf(v), sourceSignedDigestOf(v), plan.removal})
	if err != nil {
		return "", err
	}
	// Retain the original allowance if a shared download has already arrived.
	// Every additional download changes the digest, including a change in size.
	// Only hashes travel in the CLI argument, never a publisher's tool names.
	_, prior, _ := strings.Cut(approved, ".")
	var downloads []string
	if prior != "" {
		downloads = strings.Split(prior, ".")
	}
	for _, need := range v.downloads {
		id := sha256.Sum256([]byte(fmt.Sprintf("%q/%d", need.Name, need.Bytes)))
		if token := hex.EncodeToString(id[:]); !slices.Contains(downloads, token) {
			downloads = append(downloads, token)
		}
	}
	suffix := ""
	if len(downloads) > 0 {
		suffix = "." + strings.Join(downloads, ".")
	}
	sum := sha256.Sum256(append(encoded, suffix...))
	return hex.EncodeToString(sum[:]) + suffix, nil
}

func (a *Apps) planAdd(ctx context.Context, plan *Plan, v *view) error {
	switch {
	case v.Origin == repocontract.AppOwn:
		plan.Blocked = "You made an app with this name yourself, so this one cannot be added next to it."
	case v.Origin != "":
		plan.Blocked = "This app is already on this computer."
	case v.source == nil:
		plan.Blocked = v.notOffered()
	}
	if err := v.triedBefore(plan); err != nil || plan.Blocked != "" {
		return err
	}
	if err := a.pricePackage(ctx, plan, v); err != nil {
		return err
	}
	if v.source != nil {
		plan.say(fmt.Sprintf("%s %s from %s is added from %s.", v.title(), v.Offered.Version, v.Offered.Publisher, v.sourceWords()))
	} else {
		plan.say(fmt.Sprintf("%s %s from %s is added.", v.title(), v.Offered.Version, v.Offered.Publisher))
	}
	look, err := a.planData(ctx, plan, *v, v.Offered, nil)
	if err != nil {
		return err
	}
	if !look.Nothing && !plan.Data.Kept {
		plan.say(v.title() + " will use your saved data.")
	}
	return a.sayCopy(plan, *v, look)
}

func (a *Apps) planUpdate(ctx context.Context, plan *Plan, v *view) error {
	mine := false
	if v.source == nil && v.installed != nil && v.installed.SourceKind != "" && v.installed.SourceKind != SourceOfficial {
		plan.Blocked = "This app came from a separate source, so it is updated from that source again."
	} else {
		switch v.Update {
		case UpdateAvailable:
		case UpdateCurrent:
			plan.Blocked = "You already have the newest one."
		case UpdateChangedHere:
			if mine = plan.Wish.SetMineAside; !mine {
				plan.Blocked, plan.Allow = "You changed this one, so it is not replaced.", AllowSetMineAside
			}
		case UpdateWithdrawn:
			plan.Blocked = "This app is no longer offered. It keeps working."
		case UpdateOtherPublisher:
			plan.Blocked = fmt.Sprintf("Yours is from %s and the one on offer is from %s, so it is not replaced.", v.publisherHere(), v.offeredPublisher())
		default:
			if v.Origin == "" {
				plan.Blocked = "This app is not on this computer."
			} else if v.source != nil {
				plan.Blocked = "There is nothing newer."
			} else if plan.Blocked = v.notOffered(); plan.Blocked == "" {
				plan.Blocked = "There is nothing newer."
			}
		}
	}
	if plan.Blocked == "" {
		changed, err := v.folder.mine(ctx, v.Offered.ID)
		if err != nil {
			return err
		}
		if changed > 0 {
			plan.Blocked = "You changed a copy of that one, and it is still here. Go back to it, or delete it first."
		}
	}
	if err := v.triedBefore(plan); err != nil || plan.Blocked != "" {
		return err
	}
	if err := a.pricePackage(ctx, plan, v); err != nil {
		return err
	}
	if v.source != nil {
		plan.say(fmt.Sprintf("%s is updated to %s of %s from %s.", v.title(), v.Offered.Version, day(v.Offered.ReleasedAt), v.sourceWords()))
	} else {
		plan.say(fmt.Sprintf("%s is updated to %s of %s.", v.title(), v.Offered.Version, day(v.Offered.ReleasedAt)))
	}
	if mine {
		plan.say(fmt.Sprintf("You changed %s of the one you have now. That copy is kept until you delete it yourself, and you can go back to it.", files(v.ChangedFileCount)))
	} else {
		plan.say("The one you have now is kept, so you can go back.")
	}
	look, err := a.planData(ctx, plan, *v, nil, nil)
	if err != nil {
		return err
	}
	return a.sayCopy(plan, *v, look)
}

func (a *Apps) planGoBack(ctx context.Context, plan *Plan, v view) error {
	target, err := v.target(plan.Wish)
	switch {
	case err != nil:
		return err
	case v.installed == nil:
		plan.Blocked = "There is no earlier one to go back to."
	case target == nil && v.location.Shadowed != "":
		plan.Blocked = "There is no earlier one. Remove this one to use the one that came with Vrooli."
	case target == nil:
		plan.Blocked = "There is no earlier one to go back to."
	}
	if plan.Blocked != "" {
		return nil
	}
	target.Reused, target.DownloadBytes = true, 0
	if a.bundled {
		target.Included = a.catalog.Included(target.entry.SHA256)
		target.Qualified = a.qualified(target.entry)
	}
	plan.To = &target.Release
	look, err := a.planData(ctx, plan, v, &target.Release, func(c appdata.Copy) bool { return c.Release == target.ID })
	if err != nil {
		return err
	}
	same := target.ID == v.installed.ID
	if same && plan.Wish.DataCopy == "" {
		plan.Blocked = "You already use that one."
		return nil
	}
	if !same {
		changed, err := v.folder.changedFiles(ctx, target)
		if err != nil {
			return err
		}
		plan.say(fmt.Sprintf("%s goes back to %s of %s.", v.title(), target.Version, day(target.ReleasedAt)))
		if len(changed) > 0 && a.bundled {
			return appdata.Refusal("This earlier copy has changed on this computer. Only an unchanged, verified release can run.")
		}
		if len(changed) > 0 {
			plan.say(fmt.Sprintf("You changed %s of that one, so Vrooli has not checked it.", files(len(changed))))
		}
		if v.ChangedFileCount > 0 {
			plan.say(fmt.Sprintf("You changed %s of the one you have now. That copy is kept until you delete it yourself.", files(v.ChangedFileCount)))
		}
	}
	wanted, err := plan.Data.wanted(plan.Wish.DataCopy)
	if err != nil {
		return err
	}
	if wanted.ID != "" {
		if !plan.Data.Kept {
			plan.Blocked = "There is not enough room to put the older copy of what you made in place."
			return nil
		}
		plan.say(fmt.Sprintf("What you made with it is again as it was on %s. What you have now is kept as a copy.", at(wanted.KeptAt)))
	} else {
		plan.say("What you made with it stays as it is now. The earlier one may not be able to read what the newer one wrote.")
		plan.sayReadable()
	}
	return a.sayCopy(plan, v, look)
}

// sayReadable offers the copies of the data that the earlier release can read.
func (p *Plan) sayReadable() {
	switch copies := p.Data.Copies; len(copies) {
	case 0:
	case 1:
		p.say(fmt.Sprintf("There is a copy from %s that it can read. You can use that instead.", at(copies[0].KeptAt)))
	default:
		p.say(fmt.Sprintf("There are %d copies that it can read, the newest from %s. You can use one of them instead.", len(copies), at(copies[0].KeptAt)))
	}
}

// target is the release that a wish to go back means, or nil.
func (v view) target(wish Wish) (*placed, error) {
	id := wish.Release
	if id == "" && wish.DataCopy != "" {
		copies, err := v.folder.data.Copies()
		if err != nil {
			return nil, err
		}
		for _, kept := range copies {
			if kept.ID() != wish.DataCopy {
				continue
			}
			// The release that left it, or the one in use when that can read it.
			if id = kept.Release; id == "" || !v.folder.has(id) {
				id = ""
				if v.installed != nil && canRead(&v.installed.Release, kept) {
					id = v.installed.ID
				}
			}
		}
		if id == "" {
			return nil, fmt.Errorf("%q is not a copy that can be used here", wish.DataCopy)
		}
	}
	switch {
	case id == "" || v.previous != nil && v.previous.ID == id:
		return v.previous, nil
	case v.installed != nil && v.installed.ID == id:
		return v.installed, nil
	}
	for _, mine := range v.SetAside {
		if mine.ID == id {
			return v.folder.release(id)
		}
	}
	return nil, fmt.Errorf("%q is not a copy of this app that is on this computer", id)
}

func (a *Apps) planRemove(ctx context.Context, plan *Plan, v view) error {
	switch v.Origin {
	case repocontract.AppAdded:
	case repocontract.AppBundled:
		plan.Blocked = "This app came with Vrooli, so it can be put away but not removed."
	case repocontract.AppOwn:
		plan.Blocked = "You made this app yourself. Only you can delete its folder."
	default:
		plan.Blocked = "This app is not on this computer."
	}
	if plan.Blocked != "" {
		return nil
	}
	bundled := v.location.Shadowed != ""
	look, err := a.planData(ctx, plan, v, nil, func(c appdata.Copy) bool { return bundled && c.Release == "" })
	var refused appdata.Refusal
	if errors.As(err, &refused) && !plan.Wish.DeleteData && plan.Wish.DataCopy == "" {
		plan.Data, err = &DataPlan{}, nil // It stays where it is, wherever that is.
	}
	if err == nil && plan.Wish.DeleteData {
		err = v.folder.data.MayDelete()
	}
	if errors.As(err, &refused) && plan.Wish.DeleteData {
		plan.Blocked = refused.Error() + " You can also remove the app and leave what you made where it is."
		return nil
	}
	if err != nil {
		return err
	}
	wanted, err := plan.Data.wanted(plan.Wish.DataCopy)
	if err != nil {
		return err
	}
	if wanted.ID != "" && !plan.Data.Kept {
		plan.Blocked = "There is not enough room to put the older copy of what you made in place."
		return nil
	}
	plan.Data.Kept = false
	plan.say(v.title() + " is stopped and removed.")
	if v.ChangedFileCount > 0 {
		plan.say("You changed this one. Your changes to its files are deleted too.")
	}
	if len(v.SetAside) > 0 {
		dates := make([]string, len(v.SetAside))
		for i, mine := range v.SetAside {
			dates[i] = at(mine.SetAsideAt)
		}
		plan.say(fmt.Sprintf("The earlier copies that you changed are deleted too, from: %s.", strings.Join(dates, "; ")))
	}
	copies, err := v.copies(plan.Wish)
	if err != nil {
		return err
	}
	var mine []string
	for _, kept := range copies {
		if kept.Mine() {
			mine = append(mine, at(kept.KeptAt))
		}
	}
	switch {
	case plan.Wish.DeleteData:
		if err := a.sayDeleted(plan, v, look, mine); err != nil {
			return err
		}
	case wanted.ID != "":
		plan.say(fmt.Sprintf("What you made with it is again as it was on %s. What you have now is kept as a copy.", at(wanted.KeptAt)))
	default:
		plan.say("What you made with it stays on this computer.")
	}
	if len(copies) > len(mine) && !plan.Wish.DeleteData {
		plan.say("The copies of it that Vrooli made before updates are deleted.")
	}
	if len(mine) > 0 && !plan.Wish.DeleteData {
		plan.say(fmt.Sprintf("These older copies of it stay until you delete them, from: %s.", strings.Join(mine, "; ")))
	}
	if !bundled {
		return nil
	}
	plan.say("The one that came with Vrooli is used again.")
	if !plan.Wish.DeleteData && wanted.ID == "" {
		plan.say("It may not be able to read what the newer one wrote.")
		plan.sayReadable()
	}
	return nil
}

// sayDeleted says what goes when a person wants everything deleted, and what
// does not.
func (a *Apps) sayDeleted(plan *Plan, v view, look appdata.Look, mine []string) error {
	plan.say("Everything you made with it is deleted. This cannot be undone.")
	if len(look.Linked) > 0 {
		plan.say(fmt.Sprintf("That includes what you moved to %s.", some(look.Linked)))
	}
	if len(mine) > 0 {
		plan.say(fmt.Sprintf("The older copies of it are deleted too, from: %s.", strings.Join(mine, "; ")))
	}
	if len(look.Outside) > 0 {
		plan.say(fmt.Sprintf("Links in it lead to %s. What is there is not deleted.", some(look.Outside)))
	}
	engines, err := a.engines(v)
	if err != nil {
		return err
	}
	if len(engines) > 0 {
		plan.say(fmt.Sprintf("What it keeps in %s is not deleted.", strings.Join(engines, " and ")))
	}
	plan.say("Keys that you gave it are not deleted. They are in Secrets Manager.")
	return nil
}

func planDeleteCopy(plan *Plan, v view) error {
	copies, err := v.folder.data.Copies()
	if err != nil {
		return err
	}
	for _, kept := range copies {
		if kept.ID() == plan.Wish.DeleteCopy {
			if err := v.folder.data.MayDrop(kept.ID()); err != nil {
				return err
			}
			plan.say(fmt.Sprintf("The copy of what you made with %s until %s is deleted (%s). This cannot be undone.", v.title(), at(kept.KeptAt), Size(kept.Bytes)))
			plan.say("What you use now stays as it is.")
			return nil
		}
	}
	return fmt.Errorf("%q is not a copy of what you made with this app", plan.Wish.DeleteCopy)
}

func planRemoveAside(plan *Plan, v view) error {
	for _, mine := range v.SetAside {
		if mine.ID != plan.Wish.Release {
			continue
		}
		plan.say(fmt.Sprintf("The copy of %s that you changed and kept on %s is deleted, with your changes to %s.", v.title(), at(mine.SetAsideAt), files(mine.ChangedFileCount)))
		copies, err := v.folder.data.Copies()
		if err != nil {
			return err
		}
		for _, kept := range copies {
			if kept.Release == mine.ID && !kept.Mine() {
				plan.say(fmt.Sprintf("The copy of what you made with it until %s is deleted too.", at(kept.KeptAt)))
			}
		}
		plan.say("This cannot be undone. The one you use now stays as it is.")
		return nil
	}
	return fmt.Errorf("%q is not a copy that you changed and kept", plan.Wish.Release)
}

// triedBefore stops a release that was tried here and left a copy that is a
// person's, until a person wants it again. Otherwise whatever updates by itself
// would leave another copy each time.
func (v view) triedBefore(plan *Plan) error {
	if plan.Blocked != "" {
		return nil
	}
	copies, err := v.folder.data.Copies()
	if err != nil {
		return err
	}
	for _, kept := range copies {
		if kept.Why != appdata.WhyTried || kept.Release != v.Offered.ID {
			continue
		}
		tried := fmt.Sprintf("This one was tried here on %s and did not work. What was made with it then is kept.", at(kept.KeptAt))
		if plan.Wish.TryAgain {
			plan.say(tried)
			return nil
		}
		plan.Blocked, plan.Allow = tried+" Wait for a newer one, say that you want to try it again, or delete that copy.", AllowTryAgain
		return nil
	}
	return nil
}

func (v view) notOffered() string {
	switch {
	case v.listed == nil && !v.listGood && v.Origin != repocontract.AppOwn:
		return "The list of apps cannot be read right now, so nobody can say whether this app is on offer. Try again later."
	case v.listed == nil:
		return "This app is not on offer."
	case v.Offered == nil:
		return "There is no version of this app for this computer."
	}
	return ""
}

// publisherHere is who published the copy on this computer.
func (v view) publisherHere() string {
	if v.installed != nil {
		return v.installed.Publisher
	}
	return component.VrooliPublisher
}

func (v view) title() string {
	if v.Name != "" {
		return v.Name
	}
	return v.ID
}
