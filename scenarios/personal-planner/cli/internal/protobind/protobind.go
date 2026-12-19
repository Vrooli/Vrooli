// Package protobind adds cli-core's descriptor-driven handlers for the
// methods a domain does not render by hand.
package protobind

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Bind adds the generated handler for each listed method of service to
// bindings. Methods in reads render as lists; the rest as mutations.
func Bind(core *cliapp.ScenarioApp, service protoreflect.FullName, bindings map[string]cliapp.PrimitiveHandler, methods []string, reads map[string]bool) error {
	generated, err := cliapp.ProtoPrimitiveBindings(core, service, cliapp.ProtoBindingOptions{}, reads)
	if err != nil {
		return fmt.Errorf("proto bindings: %w", err)
	}
	for _, method := range methods {
		key := string(service.Name()) + "." + method
		handler, ok := generated[key]
		if !ok {
			return fmt.Errorf("%s is not on the proto service", key)
		}
		if _, taken := bindings[key]; taken {
			return fmt.Errorf("%s already has a hand-written handler", key)
		}
		bindings[key] = handler
	}
	return nil
}
