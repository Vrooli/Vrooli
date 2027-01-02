package domain

// OperationRunRow pairs a durable operation with the deployment identity facets
// the deployment performance measures filter by. It is the read shape of the
// terminal-operation listing: the operation record is the timing source of
// truth and the deployment facets come from its owning deployment row.
type OperationRunRow struct {
	Operation   *CloudOperation
	ScenarioID  string
	Environment string
	TargetKey   string
}
