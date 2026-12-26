package calendar

// Work statuses of the retired source intake: an app's reservation held
// work Planner did not own. Nothing creates them any more (apps request
// time through internal/requests), but workspaces may still hold such work,
// which stays outside the owner's scheduling and the placer.
const (
	SourceManagedWorkStatus  = "source_managed"
	SourceReleasedWorkStatus = "source_released"
)
