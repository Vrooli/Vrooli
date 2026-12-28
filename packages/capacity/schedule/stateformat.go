package schedule

import (
	"reflect"

	ledger "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/stateformat"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

// StateFormat describes the shared queue. Its data belongs to the runners
// across a root transition. Restoring a snapshot could requeue a command
// whose result was committed after the snapshot, or lose a new submission.
func StateFormat() (stateformat.Store, error) {
	command, err := stateformat.DigestTypes(reflect.TypeFor[Command]())
	if err != nil {
		return stateformat.Store{}, err
	}
	const version = stateformat.Version(SchemaVersion)
	return stateformat.Store{
		Name: "capacity-schedule", Write: version, Reads: []stateformat.Version{version},
		Schemas: map[stateformat.Version]string{
			version: stateformat.ComposeDigest(stateformat.DigestDDL(schemaSQL), command, timeLayout, roundSeparator),
		},
		External: true,
		Vocabulary: stateformat.CanonicalVocabulary(
			string(StateQueued), string(StateDeferred), string(StateRunning),
			string(StateCompleted), string(StateFailed), string(StateCanceled),
			runOutcomeRunning, runOutcomeCompleted, runOutcomeFailed, runOutcomeCanceled, runOutcomeDeferred, runOutcomeExpired,
			string(TierInteractive), string(TierService), string(TierBatch),
			string(StartQuiet), string(StartNow), string(StartAt), AskedByAgent, KindCommand,
			string(FailureOutOfMemory), string(FailureOutOfGPUMemory), string(FailureTimeLimit), string(FailureCommand), string(FailureLeaseLost),
			string(kernel.NotDue), string(kernel.Downtime), string(kernel.BusyAhead), string(kernel.NoRoom), string(ledger.HoldPermission), holdError,
		),
	}, nil
}
