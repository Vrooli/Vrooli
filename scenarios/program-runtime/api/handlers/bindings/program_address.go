package bindings

import (
	"strings"

	bindingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/bindings"
	internalprograms "program-runtime/internal/programs"
)

// ProgramAddress is the callable namespace exposed to Program Runtime source.
// A binding's governed ID stays stable while browser session operations use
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
	if b, ok := internalprograms.LookupBrowserBinding(binding.GetId()); ok {
		return ProgramAddress{Namespace: "browser", Group: b.Group, Command: b.Command}
	}
	return ProgramAddress{
		Namespace: strings.ReplaceAll(binding.GetScenario(), "-", "_"),
		Group:     binding.GetGroup(), Command: binding.GetCommand(),
	}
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

// ProgramBindingSpec publishes one identical callable address and scope for
// interactive cells and pinned, declared programs.
func ProgramBindingSpec(binding *bindingsv1.Binding, digest string) internalprograms.BindingSpec {
	scenario := binding.GetScenario()
	address := ProgramBindingAddress(binding)
	return internalprograms.BindingSpec{
		ID: binding.GetId(), ContractDigest: digest, Signature: binding.GetSignature(),
		Namespace: address.Namespace, Scenario: scenario, Group: address.Group, Command: address.Command, Effect: binding.GetEffect(),
		Reachable: binding.GetReachable(), ReachabilityReason: binding.GetReachabilityReason(), DemandStart: scenario != "program-runtime",
		RowsField: binding.GetRowsField(), MetaFields: binding.GetMetaFields(), RowFieldCandidates: binding.GetRowFieldCandidates(),
	}
}
