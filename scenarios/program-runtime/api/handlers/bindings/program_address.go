package bindings

import (
	"strings"

	bindingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/bindings"
	internalprograms "program-runtime/internal/programs"
)

// ProgramAddress is the callable namespace exposed to Program Runtime source.
// A binding's governed ID stays stable while selected BAS broker operations use
// the shorter `browser` alias and root command paths.
type ProgramAddress struct {
	Namespace string
	Group     string
	Command   string
}

// ProgramBindingAddress is the canonical mapping from a registry descriptor
// to the Python callable address. Keep source preflight and kernel binding
// construction on this same mapping.
func ProgramBindingAddress(binding *bindingsv1.Binding) ProgramAddress {
	if binding == nil {
		return ProgramAddress{}
	}
	namespace := strings.ReplaceAll(binding.GetScenario(), "-", "_")
	group, command := binding.GetGroup(), binding.GetCommand()
	if IsBrowserSessionBindingID(binding.GetId()) {
		namespace = "browser"
	}
	switch binding.GetId() {
	case BrowserRunTaskBindingID:
		group, command = "", "run_task"
	case "browser-automation-studio/session/observe":
		group, command = "", "observe"
	case "browser-automation-studio/session/act":
		group, command = "", "act"
	case "browser-automation-studio/session/promote-trace":
		group, command = "", "promote_trace"
	case "browser-automation-studio/session/draft-trace":
		group, command = "", "draft_trace"
	case "browser-automation-studio/task/replay-flow":
		group, command = "", "replay_flow"
	}
	return ProgramAddress{Namespace: namespace, Group: group, Command: command}
}

// ProgramBindingNames returns the root namespace and exact callable path that
// source may use for this registry descriptor. All source adapters should use
// this projection so runtime admission, static preflight, and write checks
// agree on broker aliases.
func ProgramBindingNames(binding *bindingsv1.Binding) []string {
	address := ProgramBindingAddress(binding)
	if address.Namespace == "" {
		return nil
	}
	spec := internalprograms.BindingSpec{
		Namespace: address.Namespace,
		Scenario:  binding.GetScenario(),
		Group:     address.Group,
		Command:   address.Command,
	}
	names := []string{strings.ReplaceAll(address.Namespace, "-", "_")}
	names = append(names, internalprograms.DeclaredBindingNames([]internalprograms.BindingSpec{spec})...)
	return names
}
