package schedule

import "os"

func exitStatus(state *os.ProcessState) int { return state.ExitCode() }

// largestProcessBytes is not reported for an ended process on this host.
func largestProcessBytes(*os.ProcessState) int64 { return 0 }
