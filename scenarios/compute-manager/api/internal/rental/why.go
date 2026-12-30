package rental

import (
	"context"
	"errors"
	"strings"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/provider"
)

// Why is a reason in two forms. The code is for a page, which has its own words
// for it in each language. The sentence is for agents, for the command line and
// for a page that does not know the code.
type Why struct {
	Code   string
	Reason string
	// Subject is what the words need to name: a task's title or a provider.
	Subject string
	// Detail is what another app or a provider said, in its own words.
	Detail string
}

// of names what the reason is about. The sentence has a % where it goes.
func (w Why) of(subject string) Why {
	w.Subject, w.Reason = subject, strings.Replace(w.Reason, "%", subject, 1)
	return w
}

// said adds another's own words, which have no code here.
func (w Why) said(detail string) Why {
	w.Detail, w.Reason = detail, w.Reason+" "+detail
	return w
}

// Reasons a change cannot be made.
var (
	whyNoLimit        = Why{Code: "no_limit_set", Reason: "Choose a monthly limit first."}
	whyOverLimit      = Why{Code: "over_limit", Reason: "This goes over your monthly limit."}
	whyNoExchangeRate = Why{Code: "no_exchange_rate", Reason: "Today's exchange rate is not known, so this cannot be checked against your limit."}
	whyKeyRefused     = Why{Code: "key_refused", Reason: "% refuses the key. Connect it again."}
	whyLookOnly       = Why{Code: "look_only", Reason: "You allowed only looking at %."}
	whyNotConnected   = Why{Code: "not_connected", Reason: "% is not connected."}
	whyCreditTooSmall = Why{Code: "credit_too_small", Reason: "Your Vrooli credit does not cover this much time at once."}
	whyCreditNotSetUp = Why{Code: "credit_not_set_up", Reason: "Vrooli credit is not set up here."}
	whyCreditTooLow   = Why{Code: "credit_too_low", Reason: "There is not enough Vrooli credit."}
	whySoldOutAt      = Why{Code: "sold_out", Reason: "Sold out at % just now."}
	whySoldOut        = Why{Code: "sold_out", Reason: "Sold out just now."}

	whyEndChangePending = Why{Code: "end_change_pending", Reason: "Another change of the end time is not finished yet."}
	whyRentingOff       = Why{Code: "changes_off", Reason: "Renting at % is switched off."}
	whyChangesOffAt     = Why{Code: "changes_off", Reason: "Changes at % are switched off."}
	whyChangesOff       = Why{Code: "changes_off", Reason: "Changes at this provider are switched off."}
	whyBridgeNotSetUp   = Why{Code: "bridge_not_set_up", Reason: "A rented computer cannot be joined yet, because Bridge is not set up."}
	whyBridgeCannotJoin = Why{Code: "bridge_cannot_join", Reason: "A rented computer cannot be joined yet, because the Bridge app on this computer is too old or does not answer."}
	whyContainer        = Why{Code: "container_cannot_join", Reason: "% rents containers, not whole computers, and Vrooli cannot join a container. Rent from another provider."}
	whyNoPriceAt        = Why{Code: "no_price", Reason: "% publishes no price for this, so it cannot be rented safely."}
	whyNoPrice          = Why{Code: "no_price", Reason: "This provider publishes no price, so it cannot be rented safely."}
	whyPersonOnlyKeep   = Why{Code: "person_only_keep", Reason: "Only a person can keep a computer on without an end."}
	whyPersonOnlyAgree  = Why{Code: "person_only_rounds", Reason: "Only a person can agree to renting again later."}
	whyPersonOnlyRounds = Why{Code: "person_only_rounds", Reason: "Only a person can change when a task rents again."}
	whyNotOn            = Why{Code: "not_on", Reason: "This computer is not on."}
	whyEnded            = Why{Code: "ended", Reason: "It already ended."}
	whyEnding           = Why{Code: "ending", Reason: "It is already ending."}
	whyFilesNeedItOn    = Why{Code: "files_need_it_on", Reason: "Its files can only be copied while it is on."}
	whyRunsAllTheTime   = Why{Code: "runs_all_the_time", Reason: "\"%\" runs all the time, so its tasks are never done. End it at a time instead."}
	whyNotLeaving       = Why{Code: "not_leaving", Reason: "It is not waiting to leave."}
	whyCannotPark       = Why{Code: "cannot_park", Reason: "This provider cannot keep a copy of a computer, so it cannot be parked."}
	whyParkPriceUnknown = Why{Code: "park_price_unknown", Reason: "This provider does not say what keeping a copy costs, so it cannot be parked safely."}
	whyNothingKept      = Why{Code: "nothing_kept", Reason: "Nothing of it is kept, so it cannot come back."}
	whyAlreadyBack      = Why{Code: "already_back", Reason: "It was brought back already, as \"%\"."}
	whyStillSettling    = Why{Code: "still_settling", Reason: "Its last time on is still being settled. Try again in a minute."}
	whyCannotMoveNow    = Why{Code: "cannot_move_now", Reason: "Only a computer that is on, and is not leaving, can be moved."}
	whyWebsiteThere     = Why{Code: "website_there", Reason: "Moving a website is not possible yet."}
	whyNoTasksYet       = Why{Code: "no_tasks_yet", Reason: "A new computer cannot take tasks yet."}
	whyEndsBeforeMove   = Why{Code: "ends_before_move", Reason: "It ends before the move could finish."}
	whyCannotCopyYet    = Why{Code: "cannot_copy_yet", Reason: "Copying files from a rented computer is not available yet."}
	whyFilesCannotCopy  = Why{Code: "files_cannot_copy", Reason: "Its files cannot be copied:"}
	whyLeftoverGone     = Why{Code: "leftover_gone", Reason: "It is not there any more."}
	whyNotOurs          = Why{Code: "not_ours", Reason: "Vrooli did not rent this, so it only reports it. Delete it on %'s own site."}
	whyDiskStays        = Why{Code: "leftover_cannot_copy", Reason: "Its files cannot be copied first, so it is not deleted here. Delete it on %'s own site."}
)

// Reasons an agent hears no, or a person is asked.
var (
	whyAgentsNotAllowed = Why{Code: "agents_not_allowed", Reason: "Agents may not rent here. A person can allow it."}
	whyNotTheAgents     = Why{Code: "not_the_agents", Reason: "This ends or changes something the agent did not rent."}
	whyTreasuryRefused  = Why{Code: "treasury_refused", Reason: "Treasury did not take the yes, so the agent may not spend it:"}
	whyDearerThanAsked  = Why{Code: "dearer_than_asked", Reason: "It costs more now than when the agent asked. Choose a cheaper offer or say no."}
	whyPersonSaidNo     = Why{Code: "person_said_no", Reason: "A person said no."}
	whyNobodyAnswered   = Why{Code: "nobody_answered", Reason: "Nobody answered in time."}
)

// Reasons a change ended without doing what it was for.
var (
	whyReplaced          = Why{Code: "replaced", Reason: "Something newer replaced this."}
	whyWatcherEndedIt    = Why{Code: "watcher_ended_it", Reason: "The watcher ended it at its end time."}
	whyEndedFirst        = Why{Code: "ended_first", Reason: "It ended first."}
	whyLeftOut           = Why{Code: "left_out", Reason: "It was left out."}
	whyWasOffAtStart     = Why{Code: "was_off_at_start", Reason: "This computer was off when it should have started."}
	whyPriceUnread       = Why{Code: "price_unread", Reason: "The provider did not say what it costs."}
	whyProviderUnread    = Why{Code: "provider_unread", Reason: "The provider or its account could not be read."}
	whyLastRoundOn       = Why{Code: "last_round_on", Reason: "The computer of the round before was still on."}
	whyJoinFailed        = Why{Code: "join_failed", Reason: "Bridge could not join this computer."}
	whyMonitorUnready    = Why{Code: "monitor_failed", Reason: "System Monitor cannot be started there yet, so no task runs on it."}
	whyMonitorFailed     = Why{Code: "monitor_failed", Reason: "System Monitor does not run there yet, so no task can. We try again:"}
	whyMonitorLimited    = Why{Code: "monitor_limited", Reason: "That computer is limited, so System Monitor was not started there and no task runs on it."}
	whyMonitorNotArrived = Why{Code: "monitor_not_arrived", Reason: "No task can run there."}.said("System Monitor did not arrive there.")
	whyTookNoTasks       = Why{Code: "took_no_tasks", Reason: "It could not take tasks, so it ended again."}
	whyEndedBeforeStart  = Why{Code: "ended_before_start", Reason: "Ended before it started."}
	whyEndBeforeStart    = Why{Code: "end_before_start", Reason: "Its end came before it could start."}
	whyNotInTime         = Why{Code: "not_in_time", Reason: "It could not start in time."}
	whyReplacedNotOn     = Why{Code: "replaced_not_on", Reason: "The computer it should replace is not on any more."}
	whyPriceWentUp       = Why{Code: "price_went_up", Reason: "The price went up after you agreed to it."}
	whyProviderRefused   = Why{Code: "provider_refused", Reason: "The provider refused:"}
	whyNoSuchComputer    = Why{Code: "no_such_computer", Reason: "The provider has no such computer."}
	whyReplyLost         = Why{Code: "reply_lost", Reason: "The provider's answer was lost, and it has no such computer."}
	whyTasksEnding       = Why{Code: "tasks_ending", Reason: "\"%\" is still saving its work."}
	whyTasksNotOff       = Why{Code: "tasks_not_off", Reason: "Its tasks could not be taken off it yet, and they could run twice:"}
	whyParkGaveUp        = Why{Code: "park_gave_up", Reason: "Its tasks could not be taken off it, so it was not parked and is still on."}
	whyImageRefused      = Why{Code: "image_refused", Reason: "The provider refused to save an image."}
	whyImageLost         = Why{Code: "image_lost", Reason: "The provider lost the image before it was ready."}
	whyImageReplyLost    = Why{Code: "image_lost", Reason: "The provider's answer was lost, and there is no image."}
	whyWatcherSilent     = Why{Code: "watcher_silent", Reason: "The computer that keeps watch did not answer, so the old end stands."}
	whyLaterEndRefused   = Why{Code: "later_end_refused", Reason: "The provider did not take the later end, so the old one stands."}
	whyCopyTooLate       = Why{Code: "copy_too_late", Reason: "Its end time came before the copy was done."}
	whyCopyFailed        = Why{Code: "copy_failed", Reason: "The copy did not work yet:"}
	whyRestoreFailed     = Why{Code: "restore_failed", Reason: "The files are not back yet:"}
)

// Reasons something at a provider did not work.
var (
	whyNoneLeft        = Why{Code: "sold_out", Reason: "The provider has none left."}
	whyStillAttached   = Why{Code: "still_attached", Reason: "The provider says a server still uses it."}
	whyKeyTurnedDown   = Why{Code: "key_refused", Reason: "The provider refuses the key."}
	whyOnboardingKey   = Why{Code: "onboarding_key_refused", Reason: "The provider account did not take the key that lets Bridge reach a rented computer. Its API token may not register SSH keys."}
	whyMarkGone        = Why{Code: "mark_gone", Reason: "The server no longer carries our mark, so it was left alone. End it on the provider's own site."}
	whyStillEnding     = Why{Code: "still_ending", Reason: "The provider has not finished ending it."}
	whyWaitsForWatcher = Why{Code: "waits_for_watcher", Reason: "It is gone. We wait for the watcher to say when."}
	whyProviderSilent  = Why{Code: "no_answer", Reason: "The provider does not answer."}
)

// What a receipt says about files, and why some were lost.
var (
	whyHomeNotIncluded = Why{Code: "home_not_included", Reason: "The folders of tasks whose files were home already are not in this copy."}
	whyOnTheirWay      = Why{Code: "on_their_way", Reason: "This computer was off when it ended. They should be on %."}
	whyOlderCopy       = Why{Code: "older_copy", Reason: "The copy is from %. Later changes were lost:"}
	whyOnlyTaskFiles   = Why{Code: "only_task_files", Reason: "Only the files of its tasks. The rest was lost:"}
	whyNeverArrived    = Why{Code: "never_arrived", Reason: "They never reached %."}
	whyNeverJoined     = Why{Code: "never_joined", Reason: "It never joined, so nothing could read its files."}
	whyEndedOutside    = Why{Code: "ended_outside", Reason: "It was ended outside Vrooli, and a disk without a computer cannot be copied yet."}
	whyNothingCopies   = Why{Code: "nothing_can_copy", Reason: "Nothing here can copy files."}
	whyNotDoneInTime   = Why{Code: "not_done_in_time", Reason: "The copy was not done by its end time."}
)

// because says a failure at a provider, or here, in words a person can act on.
func because(err error) Why {
	var refused *provider.Refusal
	switch {
	case errors.Is(err, provider.ErrSoldOut):
		return whyNoneLeft
	case errors.Is(err, provider.ErrStillAttached):
		return whyStillAttached
	case errors.Is(err, provider.ErrOnboardingKey):
		return whyOnboardingKey
	case errors.Is(err, provider.ErrKeyRefused):
		return whyKeyTurnedDown
	case errors.Is(err, provider.ErrNotOurs):
		return whyMarkGone
	case errors.Is(err, errSettling):
		return whyStillEnding
	case errors.Is(err, provider.ErrProviderUnavailable), errors.Is(err, context.DeadlineExceeded):
		return whyProviderSilent
	case errors.As(err, &refused):
		return uncoded(refused.Error())
	}
	return uncoded(plain.Of(err, plain.Fault))
}

// uncoded is a sentence from somewhere else. A page shows it as it is.
func uncoded(text string) Why {
	if text == "" {
		return Why{}
	}
	return Why{Reason: strings.ToUpper(text[:1]) + text[1:]}
}

// tasksUnread names what did not answer. System Monitor may have, without an
// app it asks in turn.
func tasksUnread(err error, so string) Why {
	who := plain.Of(err, "System Monitor does not answer")
	return Why{Code: "tasks_unread", Reason: who + ", so nobody can tell " + so, Detail: who}
}

func treasurySilent(err error) Why {
	return Why{Code: "treasury_silent", Reason: plain.Of(err, "Treasury does not answer") + ", so agents cannot spend now."}
}

// lookedFor says why nothing seems to happen after an unclear answer.
func lookedFor(what string, asked time.Time) Why {
	return Why{Code: "looking_for_it", Reason: "The provider did not say whether it made " + what + ", so one may be there. We look for it until " + asked.Add(lostAfter).Local().Format("15:04") + "."}
}

// failed writes down why a rental is not where it should be, or that it is.
func (r *Rental) failed(why Why) { r.Failure, r.FailureCode = why.Reason, why.Code }
