package folders

import (
	"errors"
	"fmt"
)

// Reason is why a folder cannot be carried. It is stable and meant for
// programs. Detail, beside it, is meant for a person.
type Reason string

const (
	ReasonNoRoom        Reason = "no_room"
	ReasonAlreadyThere  Reason = "already_there"
	ReasonPathRefused   Reason = "path_refused"
	ReasonLinkRefused   Reason = "link_refused"
	ReasonNameRefused   Reason = "name_refused"
	ReasonNamesCollide  Reason = "names_collide"
	ReasonNoLinks       Reason = "links_not_supported"
	ReasonChanged       Reason = "changed_while_reading"
	ReasonMissing       Reason = "source_missing"
	ReasonCannotRead    Reason = "cannot_read"
	ReasonCannotWrite   Reason = "cannot_write"
	ReasonCorrupt       Reason = "corrupt"
	ReasonNotKnown      Reason = "not_known"
	ReasonNotAllowed    Reason = "not_allowed"
	ReasonCancelled     Reason = "cancelled"
	ReasonNotAnswering  Reason = "not_answering"
	ReasonNotReady      Reason = "not_ready"
	ReasonBadDescriptor Reason = "bad_description"
	// ReasonNotOurs keeps a folder that no transfer made, or that is another
	// one by now.
	ReasonNotOurs Reason = "not_ours"
)

// Refusal is an error that trying again will not cure, except ReasonCorrupt
// and ReasonNotReady, which ask for the same step again.
type Refusal struct {
	Reason Reason `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

func (r *Refusal) Error() string {
	if r.Detail == "" {
		return string(r.Reason)
	}
	return string(r.Reason) + ": " + r.Detail
}

func refuse(reason Reason, format string, args ...any) error {
	return &Refusal{Reason: reason, Detail: fmt.Sprintf(format, args...)}
}

// Refuse builds a Refusal for callers that apply their own rules.
func Refuse(reason Reason, format string, args ...any) error { return refuse(reason, format, args...) }

// ReasonOf returns the reason carried by err, or an empty reason.
func ReasonOf(err error) Reason {
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return refusal.Reason
	}
	return ""
}

// Final reports whether err settles the matter, so trying again is pointless.
func Final(err error) bool {
	switch ReasonOf(err) {
	case "", ReasonCorrupt, ReasonNotReady, ReasonNotAnswering:
		return false
	}
	return true
}

// OnlyReadings says why a computer takes no files, and what would change that.
// Whoever joined it allowed it to share its readings and nothing else.
const OnlyReadings = "This computer only shares its readings. Allow it to run work before it is used for files."

// OnlyFilesFolder follows nodestate.LimitedHere where a computer refuses a full
// path. A person there set the limit, and only they can lift it.
const OnlyFilesFolder = "work there keeps to the files folder that is made for it. Somebody there can allow more"

// Stopped says why a transfer ended in the middle, on a computer whose right
// to carry files was taken away. It holds for both directions.
const Stopped = "Stopped, because this computer now only shares its readings. No part of this folder was put in place, and the original is untouched."
