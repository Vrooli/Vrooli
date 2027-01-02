// workflow-inspect reads one local n8n export on stdin and emits counts only.
package main

import (
	"client-rehearsal/internal/rehearsals"
	"encoding/json"
	"io"
	"os"
)

func main() {
	data, err := io.ReadAll(io.LimitReader(os.Stdin, rehearsals.MaxWorkflowBytes+1))
	if err != nil {
		os.Exit(1)
	}
	report := rehearsals.InspectExport(data)
	if json.NewEncoder(os.Stdout).Encode(report) != nil {
		os.Exit(1)
	}
	if !report.Supported {
		os.Exit(2)
	}
}
