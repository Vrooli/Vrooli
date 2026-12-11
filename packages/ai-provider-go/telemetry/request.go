// Package telemetry defines the JSON handoff contract for resource-owned
// request observations passed through the AI Gateway provider adapter.
package telemetry

// OllamaGatewayContractVersion identifies the additive request_telemetry object
// emitted by resource-ollama gateway generate/chat/embed --json.
const OllamaGatewayContractVersion = "ollama.resource.gateway.v1"

const (
	OperationEmbed    = "embed"
	OperationGenerate = "generate"
	OperationChat     = "chat"

	TTFTUnavailableBuffered = "unavailable_buffered"
	TTFTNotApplicableEmbed  = "not_applicable_embedding"

	OutsideResourceScope = "outside_resource_scope"
	VRAMNotCollected     = "not_collected_by_resource"
)

// RequestTelemetry is one resource command's observation. Missing runtime
// counters remain zero/omitted; callers must not interpret them as zero cost.
// Pointer host metrics preserve missingness across the JSON boundary. It is
// scoped to one provider attempt and must not be summed across fallback models.
type RequestTelemetry struct {
	ContractVersion       string              `json:"contract_version"`
	Operation             string              `json:"operation"`
	Role                  string              `json:"role"`
	Model                 string              `json:"model"`
	RuntimeProfileVersion int                 `json:"runtime_profile_version"`
	ContextWindowTokens   int                 `json:"context_window_tokens"`
	RequestedMaxTokens    int                 `json:"requested_max_tokens,omitempty"`
	AdmissionWaitNS       int64               `json:"admission_wait_ns"`
	ProviderDurationNS    int64               `json:"provider_duration_ns"`
	LoadDurationNS        int64               `json:"load_duration_ns,omitempty"`
	PromptEvalCount       int                 `json:"prompt_eval_count,omitempty"`
	PromptEvalDurationNS  int64               `json:"prompt_eval_duration_ns,omitempty"`
	EvalCount             int                 `json:"eval_count,omitempty"`
	EvalDurationNS        int64               `json:"eval_duration_ns,omitempty"`
	TotalDurationNS       int64               `json:"total_duration_ns,omitempty"`
	TTFTAvailable         bool                `json:"ttft_available"`
	TTFTDurationNS        int64               `json:"ttft_duration_ns,omitempty"`
	TTFTStatus            string              `json:"ttft_status"`
	GatewayQueueStatus    string              `json:"gateway_queue_status"`
	RouteTotalStatus      string              `json:"route_total_status"`
	VRAMStatus            string              `json:"vram_status"`
	HostPressureBefore    *HostPressureSample `json:"host_pressure_before,omitempty"`
	HostPressureAfter     *HostPressureSample `json:"host_pressure_after,omitempty"`
}

// HostPressureSample contains aggregate RAM, swap and Linux pressure-stall
// signals sampled around one resource request. It does not attribute pressure
// to a process or expose GPU memory; absent platform signals stay nil.
type HostPressureSample struct {
	ObservedAt        string   `json:"observed_at"`
	MemTotalBytes     *int64   `json:"mem_total_bytes,omitempty"`
	MemAvailableBytes *int64   `json:"mem_available_bytes,omitempty"`
	SwapTotalBytes    *int64   `json:"swap_total_bytes,omitempty"`
	SwapFreeBytes     *int64   `json:"swap_free_bytes,omitempty"`
	CPUSomeAvg10      *float64 `json:"cpu_some_avg10,omitempty"`
	MemorySomeAvg10   *float64 `json:"memory_some_avg10,omitempty"`
	MemoryFullAvg10   *float64 `json:"memory_full_avg10,omitempty"`
	IOSomeAvg10       *float64 `json:"io_some_avg10,omitempty"`
	IOFullAvg10       *float64 `json:"io_full_avg10,omitempty"`
}
