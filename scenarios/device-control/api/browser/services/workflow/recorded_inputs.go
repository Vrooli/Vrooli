package workflow

import (
	"fmt"

	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	workflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"google.golang.org/protobuf/proto"
)

// A reviewed input belongs to one fresh playback. Reuse the normal private
// transcript, checkpoint and receipt rules before creating the execution row.
func recordingPlayback(def *workflows.WorkflowDefinitionV2, p *execution.ExecutionParameters, opts *ExecuteOptions) (*execution.ExecutionParameters, *ExecuteOptions, error) {
	if !actions.HasRecordedInputs(def) {
		return p, opts, nil
	}
	keys, err := actions.RecordedInputs(def)
	if err != nil {
		return nil, nil, err
	}
	if opts != nil {
		if opts.ResumedFromID != nil || opts.ResumeAfterStep != nil {
			return nil, nil, fmt.Errorf("%w: supply test values on a fresh run", ErrExecutionNotResumable)
		}
		if opts.ManagedSession != nil || opts.AppTarget != nil || opts.EnableFrameStreaming || opts.RequiresVideo || opts.RequiresTrace || opts.RequiresHAR || opts.RequiresPerfTrace || opts.RequiresAccessibility {
			return nil, nil, fmt.Errorf("%w: recorded inputs require a fresh browser without streaming, traces or exports", actions.ErrRecordedInputs)
		}
	}
	settings := def.GetSettings()
	if settings.GetFakeMedia() != nil || settings.GetBrowserProfile().GetProxy() != nil || len(settings.GetBrowserProfile().GetExtraHeaders()) != 0 ||
		p.GetSessionProfileId() != "" || p.GetSaveSessionProfileId() != "" || p.GetRestoreTabs() || p.GetStartUrl() != "" || p.GetBrowserProfile().GetProxy() != nil || len(p.GetBrowserProfile().GetExtraHeaders()) > 0 {
		return nil, nil, fmt.Errorf("%w: recorded inputs require a fresh isolated browser without saved sessions, media, proxies, custom headers or URL overrides", actions.ErrRecordedInputs)
	}
	for _, key := range keys {
		text, ok := p.GetInitialStore()[key].GetKind().(*common.JsonValue_StringValue)
		if !ok || len(text.StringValue) > 4096 {
			return nil, nil, fmt.Errorf("%w: supply %s as a test string of at most 4096 bytes in initial_store", actions.ErrRecordedInputs, key)
		}
	}
	if len(p.GetInitialStore()) != len(keys) || len(p.GetInitialParams())+len(p.GetEnv())+len(p.GetVariables()) > 0 {
		return nil, nil, fmt.Errorf("%w: supply only the requested test strings in initial_store", actions.ErrRecordedInputs)
	}
	var private ExecuteOptions
	if opts != nil {
		private = *opts
	}
	private.EphemeralInputs = true
	params := proto.CloneOf(p)
	if params == nil {
		params = &execution.ExecutionParameters{}
	}
	params.ArtifactConfig = &execution.ArtifactCollectionConfig{Profile: proto.String(config.ProfileNone)}
	return params, &private, nil
}
