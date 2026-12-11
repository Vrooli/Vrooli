package forge

import "errors"

// ExitTempFail is the exit status of a deferred run whose capacity admission
// was refused (EX_TEMPFAIL): the host queue holds the job for a later start
// instead of counting a failed attempt.
const ExitTempFail = 75

// ExitError lets a command choose the process exit status. main unwraps it
// with errors.As; any other error exits 1.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }

func (e *ExitError) Unwrap() error { return e.Err }

// ExitCode returns the status the process should exit with for err.
func ExitCode(err error) int {
	var exit *ExitError
	if errors.As(err, &exit) && exit.Code > 0 {
		return exit.Code
	}
	return 1
}
