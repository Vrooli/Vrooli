package exec

// DisposableCapabilityGap describes a launch guarantee that the current
// execution owner cannot enforce. Keep these at the launcher boundary so
// routes report capabilities from the owner that would have to provide them.
type DisposableCapabilityGap struct {
	Capability string `json:"capability"`
	Reason     string `json:"reason"`
}

// DisposableLaunchContract is the current explicit admission contract for
// disposable scenarios. It remains unavailable until all listed guarantees
// are enforced together by one owned launch path.
type DisposableLaunchContract struct {
	Supported bool                      `json:"supported"`
	ErrorCode string                    `json:"error_code,omitempty"`
	Missing   []DisposableCapabilityGap `json:"missing,omitempty"`
}

// CurrentDisposableLaunchContract reports the exact unsupported guarantees
// at the execution owner. In particular, per-stream log truncation is not a
// total output quota and does not cover generated build artifacts.
func CurrentDisposableLaunchContract() DisposableLaunchContract {
	return DisposableLaunchContract{
		Supported: false,
		ErrorCode: "DISPOSABLE_SCENARIO_LAUNCH_UNAVAILABLE",
		Missing: []DisposableCapabilityGap{
			{
				Capability: "instance_state_and_build_output_roots",
				Reason:     "the disposable instance roots are not mounted by the process execution owner; writable paths still follow the sandbox profile",
			},
			{
				Capability: "total_retained_output_limit",
				Reason:     "process logs have a per-stream byte cap, but generated build output and aggregate retained output have no total quota",
			},
			{
				Capability: "loopback_only_egress",
				Reason:     "the active containment backends support network denial or unrestricted networking, not loopback-only egress",
			},
			{
				Capability: "durable_child_incarnation_and_reaper",
				Reason:     "child handles and wait ownership live in the API process tracker and cannot be adopted after API restart",
			},
		},
	}
}
