// Package testlibrary builds synthetic Connect replies for terminal tests.
package testlibrary

import "encoding/json"

// Answer makes the fixture a local or paired answer according to the requested
// computer. Explicit computer fields, including a nil or mismatched identity,
// are preserved so tests can exercise a refusal.
func Answer(request []byte, response string) string {
	var to struct{ Target string }
	var answer map[string]json.RawMessage
	if json.Unmarshal(request, &to) != nil || json.Unmarshal([]byte(response), &answer) != nil || answer == nil {
		return response
	}
	if _, defined := answer["computer"]; defined {
		return response
	}
	if _, failed := answer["code"]; failed {
		return response
	}
	if to.Target == "" {
		to.Target = "local"
	}
	machine := map[string]any{"target": to.Target, "canChange": true}
	if to.Target != "local" {
		machine["id"] = to.Target
	}
	answer["computer"], _ = json.Marshal(machine)
	data, _ := json.Marshal(answer)
	return string(data)
}
