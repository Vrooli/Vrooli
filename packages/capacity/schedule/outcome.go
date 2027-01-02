package schedule

import (
	"errors"
	"fmt"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// FailureKind names why an attempt failed, for a caller that acts on it. An
// attempt whose cause is not known is command_failed, never a guess.
type FailureKind string

const (
	// FailureOutOfMemory: the host's kernel ended it for memory.
	FailureOutOfMemory FailureKind = "out_of_memory"
	// FailureOutOfGPUMemory: the command reported that the GPU had no room.
	FailureOutOfGPUMemory FailureKind = "out_of_gpu_memory"
	// FailureTimeLimit: it reached its time limit and was stopped.
	FailureTimeLimit FailureKind = "time_limit"
	// FailureCommand: the command failed for its own reasons.
	FailureCommand FailureKind = "command_failed"
	// FailureLeaseLost: its runner, or the room it held, went away.
	FailureLeaseLost FailureKind = "lease_lost"
)

// FailureError is an executor's typed failure. An error of any other type is
// recorded as command_failed.
type FailureError struct {
	Kind FailureKind
	// ExitCode is how the command ended, when it ended by itself.
	ExitCode *int
	Detail   string
}

func (e *FailureError) Error() string { return e.Detail }

// failureOf reads the kind and exit code an execution error carries.
func failureOf(err error) (FailureKind, *int) {
	var typed *FailureError
	if errors.As(err, &typed) {
		return typed.Kind, typed.ExitCode
	}
	return FailureCommand, nil
}

// Why the runner stops an execution. An executor may read them from
// context.Cause to choose how patiently to stop.
var (
	// ErrTimeLimit: the attempt has run as long as it may.
	ErrTimeLimit = errors.New("the time limit was reached")
	// errWithdrawn: the job was canceled, or another runner has it.
	errWithdrawn = errors.New("the job was withdrawn")
	// errRoomLost: the broker no longer holds the attempt's claims.
	errRoomLost = errors.New("the host took back the room it was given")
)

func peakOf(a, b capacity.Demand) capacity.Demand {
	return capacity.Demand{
		RAMBytes: max(a.RAMBytes, b.RAMBytes), CPUMilli: max(a.CPUMilli, b.CPUMilli), VRAMBytes: max(a.VRAMBytes, b.VRAMBytes),
	}
}

func validatePeak(peak capacity.Demand) error {
	if peak.RAMBytes < 0 || peak.CPUMilli < 0 || peak.VRAMBytes < 0 {
		return fmt.Errorf("%w: a measured peak cannot be negative", ErrInvalidJob)
	}
	return nil
}
