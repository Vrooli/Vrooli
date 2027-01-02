package channel

import (
	"github.com/vrooli/api-core/nodereach/jobcase"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

// The installed inventory connection has no desktop, credentials, file
// transfer or delegated services. Restrict the signed frame before any
// acknowledgements or handlers. Jobs continue to the ordinary refusal
// path so the controller can distinguish refused work from no answer.
func managedFrame(frame *channelv1.ServerFrame) bool {
	switch frame.GetPayload().(type) {
	case *channelv1.ServerFrame_Ack, *channelv1.ServerFrame_Ping, *channelv1.ServerFrame_Abort,
		*channelv1.ServerFrame_Job, *channelv1.ServerFrame_ReviewedJob:
		return true
	}
	return false
}

func managedInventory(job *channelv1.JobPush) bool {
	if !runIDPattern.MatchString(job.GetRunId()) || len(job.Outputs) != 0 || len(job.CredentialInjections) != 0 {
		return false
	}
	return (jobcase.Job{
		Scenario: job.Scenario, Verb: job.Verb, Args: job.Args, TimeoutSeconds: job.TimeoutSeconds,
	}).IsInventory()
}
