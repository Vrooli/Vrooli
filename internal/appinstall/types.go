// Package appinstall adds, updates, returns and removes apps that come as
// signed packages, and says which apps can be had.
//
// One rule holds everywhere: the file that names the current release changes
// only after the new release has answered its health check. Whatever stops this
// program, and whenever, the release that worked is still the one named.
package appinstall

import (
	"context"
	"encoding/json"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
)

// Reader answers from this computer only. It never waits for the network.
type Reader interface {
	// Library returns every app on this computer or on the kept list.
	Library(ctx context.Context) (Library, error)
}

// Operator changes things. Apps does the work in this process. CLI asks the
// vrooli command to do it, for programs that are not the control plane.
type Operator interface {
	// Refresh asks the site for its list. A failure is part of the answer:
	// the last good list stays.
	Refresh(ctx context.Context) (SiteStatus, error)
	// Plan says what a wish would do, and changes nothing.
	Plan(ctx context.Context, wish Wish) (Plan, error)
	// Apply does exactly the plan with this digest. If anything moved since,
	// it changes nothing and returns ErrPlanChanged.
	Apply(ctx context.Context, wish Wish, digest string, report func(Progress)) (Outcome, error)
}

// Library is the site's list joined with this computer by app id.
type Library struct {
	Site SiteStatus `json:"site"`
	// Apps is sorted by id.
	Apps []App `json:"apps"`
	// Withdrawn identifies delisted apps, including ones that disappeared
	// while someone was reviewing an offer. These are never offered as apps.
	Withdrawn []string `json:"withdrawn,omitempty"`
	// KeptData are the copies that only a person deletes, by app id and with the
	// newest first. Apps that were removed can have some too.
	KeptData map[string][]DataCopy `json:"kept_data,omitempty"`
	// RetainedBytes is current app data left after desktop removal. Its
	// presence does not imply a separate backup exists or can be restored.
	RetainedBytes map[string]uint64 `json:"retained_bytes,omitempty"`
	// Unreadable names apps whose files here are damaged.
	Unreadable map[string]string `json:"unreadable,omitempty"`
	// Verification names why an installed copy or its saved work is not
	// admitted, in bounded terms that eligibility can map without strings.
	Verification map[string]Verification `json:"-"`
}

// SiteStatus says how fresh the site's list is.
type SiteStatus struct {
	CanRefresh bool      `json:"can_refresh,omitempty"`
	Fresh      bool      `json:"fresh,omitempty"`
	Included   bool      `json:"included,omitempty"`
	TriedAt    time.Time `json:"tried_at,omitzero"`
	Sequence   uint64    `json:"sequence,omitempty"`
	// Reachable is false when the last try got no answer, or none was made.
	Reachable bool `json:"reachable"`
	// ListedAt is when the kept list was last confirmed. Zero: no list yet.
	ListedAt time.Time `json:"listed_at,omitzero"`
	// RefusedReason is set when the site's last answer was refused.
	RefusedReason string `json:"refused_reason,omitempty"`
}

// Price is the site's one word for how an app is offered.
type Price string

const (
	PriceIncluded Price = "included"
	PriceInPlan   Price = "in_plan"
	PriceBuy      Price = "buy"
)

// UpdateState says how the copy here stands to the one the site offers.
type UpdateState string

const (
	// UpdateNone: not here, or nothing to compare with.
	UpdateNone           UpdateState = ""
	UpdateCurrent        UpdateState = "current"
	UpdateAvailable      UpdateState = "available"
	UpdateChangedHere    UpdateState = "changed_here"
	UpdateWithdrawn      UpdateState = "withdrawn"
	UpdateOtherPublisher UpdateState = "other_publisher"
)

// maxChangedNames is how many changed files an answer names.
const maxChangedNames = 50

// Verification classifies why an installed copy or its saved work is not
// admitted for use here. It is bounded identity/ownership data, never a raw
// error, path, hash or key.
type Verification string

const (
	VerificationNone              Verification = ""
	VerificationChangedFiles      Verification = "changed_files"
	VerificationOtherInstallation Verification = "other_installation"
	VerificationOtherPublisher    Verification = "other_publisher"
	VerificationUnreadable        Verification = "unreadable"
)

// Reason returns guidance suitable for the person at this computer.
// Keep uncertainty about ownership distinct from a proven change on disk.
func (v Verification) Reason() string {
	const recover = " To open or back up your saved work, use the original Vrooli version and account."
	switch v {
	case VerificationChangedFiles:
		return "Some installed files changed on this computer. Update the app or go back to an unchanged copy to repair it."
	case VerificationOtherInstallation:
		return "This work belongs to a different Vrooli installation or account." + recover
	case VerificationOtherPublisher:
		return "This work belongs to an app from a different publisher." + recover
	case VerificationUnreadable:
		return "Vrooli could not verify this app or its saved work." + recover
	}
	return ""
}

// App is one app. Name, Tagline, IconURL and Publisher come from other people:
// show them as text. They are empty when the site does not list the app.
type App struct {
	// OfferDigest identifies the exact signed package. An inspected
	// description is valid only while both it and the list still match.
	OfferDigest string `json:"-"`
	// DesktopManifest comes from the verified launch description for the
	// selected target. It is internal input for eligibility, never CLI output.
	DesktopManifest []byte `json:"-"`
	ID              string `json:"id"`
	Name            string `json:"name,omitempty"`
	Tagline         string `json:"tagline,omitempty"`
	IconURL         string `json:"icon_url,omitempty"`
	Publisher       string `json:"publisher,omitempty"`
	Price           Price  `json:"price,omitempty"`
	// Origin is empty when the app is not on this computer.
	Origin repocontract.AppOrigin `json:"origin,omitempty"`
	// Installed is set for added apps.
	Installed *Release `json:"installed,omitempty"`
	// SourceKind and SourceFingerprint describe the installed copy's origin.
	SourceKind        SourceKind `json:"source_kind,omitempty"`
	SourceFingerprint string     `json:"source_fingerprint,omitempty"`
	// Previous can be returned to.
	Previous *Release `json:"previous,omitempty"`
	// SetAside are the copies that a person changed and kept. The newest is
	// first. Previous can be one of them.
	SetAside []SetAside `json:"set_aside,omitempty"`
	// Offered is the site's release for this system. Nil: none.
	Offered *Release    `json:"offered,omitempty"`
	Update  UpdateState `json:"update,omitempty"`
	// ChangedFileCount is how many files of the installed release were changed,
	// added or deleted on this computer, also when there is no newer release.
	ChangedFileCount int `json:"changed_file_count,omitempty"`
	// ChangedFiles names the first of them, by path inside the app. At most 50.
	ChangedFiles []string `json:"changed_files,omitempty"`
	// WithdrawnReason is one sentence from the site.
	WithdrawnReason string `json:"withdrawn_reason,omitempty"`
}

// Release is one signed package of an app.
type Release struct {
	// ID is the release's folder name. Versions repeat; this does not.
	ID         string    `json:"id"`
	Version    string    `json:"version"`
	Publisher  string    `json:"publisher"`
	ReleasedAt time.Time `json:"released_at"`
	// SourceKind and SourceFingerprint say where a third-party release came
	// from, without exposing a private path or URL. Official releases leave
	// both empty; provenance reads them as official.
	SourceKind        SourceKind `json:"source_kind,omitempty"`
	SourceFingerprint string     `json:"source_fingerprint,omitempty"`
	DownloadBytes     uint64     `json:"download_bytes"`
	ExpandedBytes     uint64     `json:"expanded_bytes,omitempty"`
	ArchiveBytes      uint64     `json:"archive_bytes,omitempty"`
	Entries           uint64     `json:"entries,omitempty"`
	Reused            bool       `json:"reused,omitempty"`
	Included          bool       `json:"included,omitempty"`
	Qualified         bool       `json:"qualified,omitempty"`
}

// SetAside is a release whose files were changed here. Only a person deletes
// it. Vrooli has not checked what was changed.
type SetAside struct {
	Release
	SetAsideAt       time.Time `json:"set_aside_at"`
	ChangedFileCount int       `json:"changed_file_count"`
}

type Action string

const (
	ActionAdd    Action = "add"
	ActionUpdate Action = "update"
	ActionGoBack Action = "go_back"
	ActionRemove Action = "remove"
	// ActionReset keeps the app and starts it with no saved data. A copy is
	// kept first unless DeleteData says the person asked for no copy.
	ActionReset Action = "reset"
)

type Wish struct {
	Action Action `json:"action"`
	App    string `json:"app"`
	// Source is a private local package stage path or HTTPS link for a
	// third-party package. It is never serialized, logged, or returned; the
	// plan digest binds only its kind and opaque fingerprint.
	Source string `json:"-"`
	// DeleteData is for ActionRemove and ActionReset. For a reset it means no
	// copy is kept, so the saved data is gone for good.
	DeleteData bool `json:"delete_data,omitempty"`
	// SetMineAside is for ActionUpdate of an app that was changed here: the
	// changed copy is kept beside the new one. Without it that is refused.
	SetMineAside bool `json:"set_mine_aside,omitempty"`
	// Release is a set-aside copy: the one to go back to, or the only thing to
	// remove. Empty: the previous release, or the whole app.
	Release string `json:"release,omitempty"`
	// DataCopy is one of Plan.Data.Copies or Library.KeptData, to use instead of
	// the data as it is now, which is kept as a copy. For ActionGoBack, also to
	// change only the data, and for ActionRemove.
	DataCopy string `json:"data_copy,omitempty"`
	// WithoutCopy goes on although there is no room to copy the data first. For
	// ActionAdd, ActionUpdate and ActionGoBack. Without it that is refused.
	WithoutCopy bool `json:"without_copy,omitempty"`
	// TryAgain is for ActionAdd and ActionUpdate of a release that was tried here
	// and left a copy that is a person's. Without it that is refused.
	TryAgain bool `json:"try_again,omitempty"`
	// DeleteCopy is one kept copy of the data, and the only thing that
	// ActionRemove then deletes. The app need not be here any more.
	DeleteCopy string `json:"delete_copy,omitempty"`
}

// MarshalPrivate encodes a wish for the server-side apply record, including
// its private source locator. Never use it for plan output, logs, or errors.
func (w Wish) MarshalPrivate() ([]byte, error) {
	raw, err := json.Marshal(w)
	if err != nil || w.Source == "" {
		return raw, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	source, err := json.Marshal(w.Source)
	if err != nil {
		return nil, err
	}
	fields["source"] = source
	return json.Marshal(fields)
}

// UnmarshalJSON restores a private source locator from a server-side apply
// record. Plan output still omits Source because it is never marshaled.
func (w *Wish) UnmarshalJSON(data []byte) error {
	type plain Wish
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if raw, ok := fields["source"]; ok {
		if err := json.Unmarshal(raw, &decoded.Source); err != nil {
			return err
		}
	}
	*w = Wish(decoded)
	return nil
}

// needsPerson reports whether the wish says by itself what Plan.NeedsPerson says.
func (w Wish) needsPerson() bool {
	w.Action, w.App, w.Source = "", "", ""
	return w != Wish{}
}

// Plan is what a wish would do.
type Plan struct {
	removal *appdata.Removal
	Wish    Wish `json:"wish"`
	// Digest names this exact plan.
	Digest string       `json:"digest"`
	Space  []VolumeCost `json:"space,omitempty"`
	From   *Release     `json:"from,omitempty"`
	To     *Release     `json:"to,omitempty"`
	// Sentences say what will be different, for a person.
	Sentences []string `json:"sentences"`
	// Data is set when another release will use what was made with the app.
	Data *DataPlan `json:"data,omitempty"`
	// NeedsPerson: it takes away, replaces or risks something that a person made.
	// Then only a person may say yes, never an agent.
	NeedsPerson bool `json:"needs_person,omitempty"`
	// Blocked is why it cannot be done, in one sentence. Empty: it can.
	Blocked string `json:"blocked,omitempty"`
	// Allow is set when a person may lift that, by asking again with this part
	// of the wish: "set_mine_aside", "without_copy" or "try_again". Whatever updates many apps,
	// or updates by itself, leaves such an app out and says why.
	Allow Allow `json:"allow,omitempty"`
}

// Allow names the part of a wish that only a person adds.
type Allow string

const (
	AllowSetMineAside Allow = "set_mine_aside"
	AllowWithoutCopy  Allow = "without_copy"
	AllowTryAgain     Allow = "try_again"
)

// DataPlan says what happens to what a person made with the app.
type DataPlan struct {
	// Bytes is how much there is now.
	Bytes uint64 `json:"bytes"`
	// Kept: a copy of it is made first. False: there is not enough room, or the
	// app is only removed.
	Kept bool `json:"kept"`
	// Copies can be asked for with Wish.DataCopy, the newest first.
	Copies []DataCopy `json:"copies,omitempty"`
}

// What DataCopy.Why can say of a copy that is a person's. Any other word is a
// reason from a later Vrooli.
const (
	KeptTried     = appdata.WhyTried
	KeptCutOff    = appdata.WhyCutOff
	KeptMeanwhile = appdata.WhyMeanwhile
	KeptReplaced  = appdata.WhyReplaced
	KeptArrived   = appdata.WhyArrived
	KeptReset     = appdata.WhyReset
)

// DataCopy is what was made with an app until one moment.
type DataCopy struct {
	ID string `json:"id"`
	// Release left it and can read it. Empty: the copy that came with Vrooli.
	Release string    `json:"release"`
	KeptAt  time.Time `json:"kept_at"`
	Bytes   uint64    `json:"bytes"`
	// Why it was kept.
	Why appdata.Why `json:"why"`
	// Folder is where a person can look at it.
	Folder string `json:"folder"`
	// Mine: it holds work that may be nowhere else, so it stays until a person
	// deletes it. The others go by themselves after later updates.
	Mine bool `json:"mine,omitempty"`
}

type Step string

const (
	StepDownload Step = "download"
	StepCheck    Step = "check"
	StepData     Step = "data"
	StepStop     Step = "stop"
	StepStart    Step = "start"
	StepSwitch   Step = "switch"
	StepReturn   Step = "return"
	StepRemove   Step = "remove"
)

type Progress struct {
	App      string `json:"app"`
	Step     Step   `json:"step"`
	Sentence string `json:"sentence"`
	// Done and Total are bytes, set only while downloading.
	Done  uint64 `json:"done,omitempty"`
	Total uint64 `json:"total,omitempty"`
}

type Outcome struct {
	App string `json:"app"`
	// Release runs now. Nil: no added release is left.
	Release *Release `json:"release,omitempty"`
	// Returned is true when the new release did not answer and the old one is
	// back. Sentence says why.
	Returned bool   `json:"returned,omitempty"`
	Sentence string `json:"sentence"`
	// Detail is the technical reason, for somebody who wants to look closer.
	Detail string `json:"detail,omitempty"`
}
