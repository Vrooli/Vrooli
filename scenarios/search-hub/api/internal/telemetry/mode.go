package telemetry

// Routing modes are stored metric labels shared by the producer and reader.
const (
	Automatic            = "automatic"
	AutomaticFallback    = "automatic_fallback"
	ExplicitScoped       = "explicit_scoped"
	ExplicitAll          = "explicit_all"
	BackgroundEvaluation = "background_evaluation"
	RoutingEvaluation    = "routing_evaluation"
	Recovery             = "recovery"
	Unknown              = "unknown"
)

// RoutingMode bounds cardinality on ingestion and when reading older rows.
func RoutingMode(mode string) string {
	switch mode {
	case Automatic, AutomaticFallback, ExplicitScoped, ExplicitAll, BackgroundEvaluation, RoutingEvaluation, Recovery:
		return mode
	default:
		return Unknown
	}
}
