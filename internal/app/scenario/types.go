package scenarioapp

import (
	"time"

	"github.com/vrooli/vrooli/internal/control"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/internal/resources"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

type StartRequest struct {
	Names     []string
	Options   lifecycle.StartOptions
	JSON      bool
	OpenAfter bool
	// TimeoutSeconds is the ceiling for the whole start; 0 = unbounded.
	TimeoutSeconds int
}

type StopRequest struct {
	Name       string
	CustomPath string
	JSON       bool
}

type RestartRequest struct {
	Name      string
	Options   lifecycle.StartOptions
	JSON      bool
	OpenAfter bool
	// TimeoutSeconds is the ceiling for the whole restart; 0 = unbounded.
	TimeoutSeconds int
	// DeployReport prints the pre-deploy change report before restarting.
	// It never changes what the restart does.
	DeployReport bool
}

type ListRequest struct {
	JSON         bool
	IncludePorts bool
}

type InfoRequest struct {
	Name string
	JSON bool
}

type StatusRequest struct {
	Name string
	JSON bool
}

type FreshnessRequest struct {
	Name    string
	Path    string
	JSON    bool
	Explain bool
	Inputs  bool
}

type ValidateEnvRequest struct {
	Name string
	JSON bool
}

type SetupRequest struct {
	Name string
	Opts lifecycle.PhaseOptions
	JSON bool
}

type (
	StartAllRequest struct{ JSON bool }
	StopAllRequest  struct{ JSON bool }
)

type PortRequest struct {
	ScenarioName string
	PortName     string
	Path         string
	JSON         bool
}

type OpenRequest struct {
	ScenarioName string
	PortName     string
	PrintURL     bool
	JSON         bool
}

type RequirementsRequest struct {
	Snapshot bool
	Args     []string
}

type HealFromSandboxRequest struct {
	MergedPath string
	DryRun     bool
}

type HealFromSandboxResponse struct {
	Affected     []string
	DryRun       bool
	StoppedCount int
}

type ValidateEnvResponse struct {
	Report resources.ScenarioEnvValidationReport
}

// WaitRequest asks for a single blocking wait on a scenario's in-flight
// start operation (see Service.Wait).
type WaitRequest struct {
	Name string
	JSON bool
	// TimeoutSeconds is the wait CEILING (not the expected duration); 0
	// applies the lifecycle default. On expiry the response carries the
	// timeout verdict/exit 124 and the awaited start is unaffected.
	TimeoutSeconds int
	// OnTransition, when non-nil, receives step/dependency transitions of
	// the awaited operation (the human heartbeat; JSON mode passes nil).
	OnTransition func(lifecycle.StartOperationView)
}

// WaitResponse is the single-return verdict of Service.Wait.
type WaitResponse struct {
	Success       bool                          `json:"success"`
	Scenario      string                        `json:"scenario"`
	Verdict       string                        `json:"verdict"`
	ExitCode      int                           `json:"exit_code"`
	Source        string                        `json:"source"`
	WaitedSeconds int                           `json:"waited_seconds"`
	Error         string                        `json:"error,omitempty"`
	Operation     *lifecycle.StartOperationView `json:"operation,omitempty"`
	// ParkedMessage, when set, means agent-manager parked the run instead of
	// this process blocking. The CLI renderer prints exactly this message.
	ParkedMessage string `json:"-"`
}

type ListPortOutput struct {
	Key            string `json:"key"`
	Step           string `json:"step,omitempty"`
	Port           int    `json:"port"`
	ListenerStatus string `json:"listener_status,omitempty"`
}

type ListItemOutput struct {
	Name               string           `json:"name"`
	Description        string           `json:"description,omitempty"`
	Version            string           `json:"version,omitempty"`
	Status             string           `json:"status"`
	Tags               []string         `json:"tags"`
	Path               string           `json:"path"`
	Ports              []ListPortOutput `json:"ports"`
	Health             any              `json:"health_status"`
	StartFailureReason string           `json:"start_failure_reason,omitempty"`
	StartFailedAt      *time.Time       `json:"start_failed_at,omitempty"`
}

func scenarioStatus(detail orchestrator.Detail) (string, string, *time.Time) {
	status := detail.Details.Status
	if detail.StartOperation != nil && detail.StartOperation.Status == scenarioruntime.StartOperationStatusFailed {
		switch detail.StartOperation.Operation {
		case "", scenarioruntime.LifecycleOperationStart: // Empty is the persisted pre-operation compatibility case.
			return "start-failed", detail.StartOperation.Error, detail.StartOperation.FinishedAt
		case scenarioruntime.LifecycleOperationRestart:
			return "restart-failed", "", nil
		case scenarioruntime.LifecycleOperationStop:
			return "stop-failed", "", nil
		default:
			return "operation-failed", "", nil
		}
	}
	return status, "", nil
}

type StatusItemOutput struct {
	Name                      string           `json:"name"`
	DisplayName               string           `json:"display_name,omitempty"`
	Description               string           `json:"description,omitempty"`
	Tags                      []string         `json:"tags"`
	Status                    string           `json:"status"`
	Processes                 int              `json:"processes"`
	Runtime                   string           `json:"runtime"`
	StartedAt                 *time.Time       `json:"started_at,omitempty"`
	Ports                     map[string]int   `json:"ports"`
	PortBindings              []ListPortOutput `json:"port_bindings,omitempty"`
	Health                    any              `json:"health_status"`
	HealthError               string           `json:"health_error,omitempty"`
	BuildIdentity             string           `json:"build_identity,omitempty"`
	RuntimeReleaseID          string           `json:"runtime_release_id,omitempty"`
	RuntimeReleaseOperationID string           `json:"runtime_release_operation_id,omitempty"`
	StartOperationID          string           `json:"start_operation_id,omitempty"`
	// StartOperation is the latest lifecycle operation record (in-flight
	// progress with ETA + recommended_next_check_seconds, or the last
	// terminal outcome); nil when never started or the registry is
	// unavailable. Populated on single-scenario status only.
	StartOperation     *lifecycle.StartOperationView `json:"start_operation,omitempty"`
	StartFailureReason string                        `json:"start_failure_reason,omitempty"`
	StartFailedAt      *time.Time                    `json:"start_failed_at,omitempty"`
}

type InfoOutput struct {
	Success  bool             `json:"success"`
	Scenario InfoScenarioData `json:"scenario"`
	Runtime  InfoRuntimeData  `json:"runtime"`
}

type InfoScenarioData struct {
	Name             string                            `json:"name"`
	DisplayName      string                            `json:"display_name,omitempty"`
	Description      string                            `json:"description,omitempty"`
	Version          string                            `json:"version,omitempty"`
	Type             string                            `json:"type,omitempty"`
	Category         string                            `json:"category,omitempty"`
	Tags             []string                          `json:"tags"`
	Path             string                            `json:"path"`
	ServicePath      string                            `json:"service_path"`
	SandboxRedirect  bool                              `json:"sandbox_redirected"`
	ConfigVersion    string                            `json:"config_version,omitempty"`
	LifecycleVersion string                            `json:"lifecycle_version,omitempty"`
	Ports            []scenariomodel.PortSummary       `json:"ports"`
	Phases           []scenariomodel.PhaseSummary      `json:"phases"`
	Generation       *scenariomodel.GenerationMetadata `json:"generation,omitempty"`
	// Branding is the scenario's own brand declaration. Without it the only way
	// to resolve a scenario to its brand slug was to read and parse
	// .vrooli/service.json directly, or to make two brand-manager calls that
	// report applied-assignment state rather than what the scenario declares.
	Branding *scenariomodel.Branding `json:"branding,omitempty"`
}

type InfoRuntimeData struct {
	Status                    string           `json:"status"`
	Processes                 int              `json:"processes"`
	Runtime                   string           `json:"runtime"`
	StartedAt                 *time.Time       `json:"started_at,omitempty"`
	Ports                     map[string]int   `json:"ports"`
	ProcessInfo               []process.Record `json:"process_records"`
	ListPorts                 []ListPortOutput `json:"list_ports"`
	HealthError               string           `json:"health_error,omitempty"`
	BuildIdentity             string           `json:"build_identity,omitempty"`
	RuntimeReleaseID          string           `json:"runtime_release_id,omitempty"`
	RuntimeReleaseOperationID string           `json:"runtime_release_operation_id,omitempty"`
	StartOperationID          string           `json:"start_operation_id,omitempty"`
}

type StatusSingleOutput struct {
	Success  bool             `json:"success"`
	Scenario StatusItemOutput `json:"scenario"`
	Info     InfoScenarioData `json:"info"`
	Runtime  InfoRuntimeData  `json:"runtime"`
	// Authentication is the configured mode, its source, and each running
	// process's observed mode; nil without an authentication profile.
	Authentication *lifecycle.AuthenticationStatus `json:"authentication,omitempty"`
}

type LifecycleItemOutput struct {
	Name               string           `json:"name"`
	Status             string           `json:"status"`
	Health             string           `json:"health,omitempty"`
	Ports              map[string]int   `json:"ports,omitempty"`
	Endpoints          []EndpointOutput `json:"endpoints,omitempty"`
	FailedDependencies []string         `json:"failed_dependencies,omitempty"`
	FailedResources    []string         `json:"failed_resources,omitempty"`
	// Verdict backs the exit-code contract (healthy | degraded | running).
	Verdict string `json:"verdict,omitempty"`
	// Operation is the durable lifecycle-operation record for this item.
	Operation *lifecycle.StartOperationView `json:"operation,omitempty"`
}

type EndpointOutput struct {
	Name        string `json:"name"`
	Key         string `json:"key"`
	Description string `json:"description,omitempty"`
	Port        int    `json:"port"`
	URL         string `json:"url"`
}

type BatchFailure struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

type BatchResponse struct {
	Verb    string
	Started []LifecycleItemOutput
	Stopped []string
	Failed  []BatchFailure
}

type ListResponse struct {
	Items        []ListItemOutput
	RunningCount int
	Failures     []scenariomodel.Failure `json:"failures,omitempty"`
}

type StatusResponse struct {
	Single   *StatusSingleOutput
	List     []StatusItemOutput
	Failures []scenariomodel.Failure `json:"failures,omitempty"`
	// Raw carries a response already rendered by an explicitly addressed
	// remote node. It bypasses local status reconstruction while preserving
	// the command's stdout contract.
	Raw []byte `json:"-"`
}

type PortSingleOutput struct {
	Success   bool   `json:"success"`
	Scenario  string `json:"scenario"`
	PortName  string `json:"port_name"`
	Step      string `json:"step,omitempty"`
	Port      int    `json:"port,omitempty"`
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
}

type PortListOutput struct {
	Success   bool             `json:"success"`
	Scenario  string           `json:"scenario"`
	Ports     []ListPortOutput `json:"ports"`
	Metadata  map[string]int   `json:"metadata,omitempty"`
	Error     string           `json:"error,omitempty"`
	ErrorCode string           `json:"error_code,omitempty"`
}

type PortResponse struct {
	Single *PortSingleOutput
	List   *PortListOutput
}

type OpenOutput struct {
	Success  bool   `json:"success"`
	Scenario string `json:"scenario"`
	PortName string `json:"port_name"`
	Port     int    `json:"port"`
	URL      string `json:"url"`
}

func BuildStatusItem(item scenariomodel.Scenario, runtime process.ScenarioRuntime) StatusItemOutput {
	return BuildStatusDetail(orchestrator.Detail{
		Scenario: item,
		Runtime:  runtime,
		Details:  scenariomodel.DescribeRuntime(item.Manifest, runtime),
	})
}

func BuildStatusDetail(detail orchestrator.Detail) StatusItemOutput {
	health := any(nil)
	if detail.Details.Health != "" {
		health = detail.Details.Health
	}
	status, startFailureReason, startFailedAt := scenarioStatus(detail)
	healthError := detail.Details.HealthError
	if status == "start-failed" {
		// A failed start is materially different from a scenario that is simply
		// stopped/off. The operation record is the durable source of the failure
		// reason; the runtime record remains failed for lifecycle ownership and
		// cleanup semantics.
		status = "start-failed"
		if healthError == "" {
			healthError = detail.StartOperation.Error
		}
	}
	return StatusItemOutput{
		Name:                      detail.Scenario.Slug,
		DisplayName:               detail.Scenario.Manifest.Service.DisplayName,
		Description:               detail.Scenario.Manifest.Service.Description,
		Tags:                      CopyStrings(detail.Scenario.Manifest.Service.Tags),
		Status:                    status,
		Processes:                 detail.Details.Processes,
		Runtime:                   detail.Details.Runtime,
		StartedAt:                 detail.Details.StartedAt,
		Ports:                     CopyIntMap(detail.Details.Ports),
		PortBindings:              RuntimePortOutputs(detail.Details.PortBindings),
		Health:                    health,
		HealthError:               healthError,
		BuildIdentity:             detail.Details.BuildIdentity,
		RuntimeReleaseID:          detail.Details.RuntimeReleaseID,
		RuntimeReleaseOperationID: detail.Details.RuntimeReleaseOperationID,
		StartOperationID:          detail.Details.StartOperationID,
		StartOperation:            detail.StartOperation,
		// The single-status surface uses health_error for the same reason; the
		// explicit list fields below keep the list projection machine-readable.
		StartFailureReason: startFailureReason,
		StartFailedAt:      startFailedAt,
	}
}

func BuildInfoData(item scenariomodel.Scenario) InfoScenarioData {
	return InfoScenarioData{
		Name:             item.Slug,
		DisplayName:      item.Manifest.Service.DisplayName,
		Description:      item.Manifest.Service.Description,
		Version:          item.Manifest.Service.Version,
		Type:             item.Manifest.Service.Type,
		Category:         item.Manifest.Service.Category,
		Tags:             CopyStrings(item.Manifest.Service.Tags),
		Path:             item.Path,
		ServicePath:      item.ServicePath,
		SandboxRedirect:  item.Redirected,
		ConfigVersion:    item.Manifest.Version,
		LifecycleVersion: item.Manifest.Lifecycle.Version,
		Ports:            item.Manifest.SortedPorts(),
		Phases:           item.Manifest.PhaseSummaries(),
		Generation:       item.Manifest.Generation,
		Branding:         item.Manifest.Branding,
	}
}

func BuildRuntimeData(manifest scenariomodel.ServiceManifest, runtime process.ScenarioRuntime) InfoRuntimeData {
	details := scenariomodel.DescribeRuntime(manifest, runtime)
	return BuildRuntimeDataFromDetails(details)
}

func BuildRuntimeDataFromDetail(detail orchestrator.Detail) InfoRuntimeData {
	return BuildRuntimeDataFromDetails(detail.Details)
}

func BuildRuntimeDataFromDetails(details scenariomodel.RuntimeDetails) InfoRuntimeData {
	return InfoRuntimeData{
		Status:                    details.Status,
		Processes:                 details.Processes,
		Runtime:                   details.Runtime,
		StartedAt:                 details.StartedAt,
		Ports:                     CopyIntMap(details.Ports),
		ProcessInfo:               CopyProcessRecords(details.ProcessInfo),
		ListPorts:                 RuntimePortOutputs(details.PortBindings),
		HealthError:               details.HealthError,
		BuildIdentity:             details.BuildIdentity,
		RuntimeReleaseID:          details.RuntimeReleaseID,
		RuntimeReleaseOperationID: details.RuntimeReleaseOperationID,
		StartOperationID:          details.StartOperationID,
	}
}

func RuntimePortOutputs(bindings []scenariomodel.RuntimePortBinding) []ListPortOutput {
	listPorts := make([]ListPortOutput, 0, len(bindings))
	for _, binding := range bindings {
		listPorts = append(listPorts, ListPortOutput{
			Key:            binding.Key,
			Step:           binding.Step,
			Port:           binding.Port,
			ListenerStatus: binding.ListenerStatus,
		})
	}
	return listPorts
}

func BuildListPorts(manifest scenariomodel.ServiceManifest, records []process.Record) ([]ListPortOutput, map[string]int) {
	bindings, ports := scenariomodel.RuntimePortBindings(manifest, records)
	return RuntimePortOutputs(bindings), CopyIntMap(ports)
}

func CopyIntMap(src map[string]int) map[string]int {
	if len(src) == 0 {
		return map[string]int{}
	}
	dup := make(map[string]int, len(src))
	for key, value := range src {
		dup[key] = value
	}
	return dup
}

func CopyStrings(values []string) []string {
	return append([]string(nil), values...)
}

func CopyProcessRecords(values []process.Record) []process.Record {
	return append([]process.Record(nil), values...)
}

func BatchResponseFromStartReport(report control.StartReport) BatchResponse {
	started := make([]LifecycleItemOutput, 0, len(report.Started))
	for _, item := range report.Started {
		started = append(started, LifecycleItemOutput{Name: item.Name, Status: "started"})
	}
	failed := make([]BatchFailure, 0, len(report.Failed))
	for _, item := range report.Failed {
		failed = append(failed, BatchFailure{Name: item.Name, Error: item.Error})
	}
	return BatchResponse{Verb: "Started", Started: started, Failed: failed}
}

func BatchResponseFromStopReport(report control.StopReport) BatchResponse {
	stopped := make([]string, 0, len(report.Stopped))
	for _, item := range report.Stopped {
		stopped = append(stopped, item.Name)
	}
	failed := make([]BatchFailure, 0, len(report.Failed))
	for _, item := range report.Failed {
		failed = append(failed, BatchFailure{Name: item.Name, Error: item.Error})
	}
	return BatchResponse{Verb: "Stopped", Stopped: stopped, Failed: failed}
}
