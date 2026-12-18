package harness

const (
	TransportStdio    = "mcp-stdio"
	TransportExternal = "external-client"
	TransportDisabled = "unavailable"
)

// NewDefaultRegistry describes the installed adapters and the optional clients.
// Discovery never launches a browser, installs a package, or starts inference.
func NewDefaultRegistry() (*Registry, error) {
	return NewRegistry(
		managed("typed-flow", "Run typed actions against current accessibility references and preview an unsaved workflow.", "", ""),
		managed("accessibility-first", "Inspect accessible controls in the current managed tab. Read only.", "", ""),
		managed("playwright-mcp", "Use the installed Playwright MCP tools on the current managed tab.", "playwright-core", "1.65.0"),
		managed("browser-use", "External Python decision loop with explicit model selection and typed browser tools.", "browser-use", "1.0.3"),
		unavailable("vision-loop", "", "", "Vision requires a separately authorized inference provider."),
		unavailable("raw-cdp", "", "", "Direct debugging would bypass session authorization."),
		unavailable("playwright-cli", "@playwright/cli", "0.1.25", "This client would control a browser directly. Select playwright-mcp to stay on the signed session."),
		unavailable("stagehand", "@browserbasehq/stagehand", "4.3.0", "No supported adapter for a borrowed session."),
	)
}

func managed(id, summary, upstream, pin string) Descriptor {
	descriptor := Descriptor{
		ID: id, Version: "1", Summary: summary, Upstream: upstream, PinnedVersion: pin,
		Transport: TransportStdio, Runtime: "Installed Device Control sidecar",
		Cost:             "No model invocation. Existing browser session charges still apply.",
		ObservationModes: []string{"accessibility-tree"},
		ActionVocabulary: []string{"click", "fill", "navigate", "keyboard", "receipt", "draft_trace"},
		EffectClasses:    []string{"observe", "page-navigation", "page-input", "draft"},
		ReplayFidelity:   "typed-flow",
		InferenceRoles:   []string{"browser-observe", "browser-act"},
	}
	if id == "accessibility-first" {
		descriptor.ActionVocabulary = nil
		descriptor.EffectClasses = []string{"observe"}
		descriptor.ReplayFidelity = "observation-only"
		descriptor.InferenceRoles = []string{"browser-observe"}
	}
	if id == "browser-use" {
		descriptor.Transport = TransportExternal
		descriptor.Runtime = "Install the pinned Browser Use Python client and supply a model explicitly."
		descriptor.Cost = "A caller-selected model may charge for inference in addition to the existing browser session."
	}
	return descriptor
}

func unavailable(id, upstream, pin, reason string) Descriptor {
	return Descriptor{ID: id, Version: "1", Summary: reason, Upstream: upstream, PinnedVersion: pin, Transport: TransportDisabled, ReplayFidelity: "unqualified"}
}
