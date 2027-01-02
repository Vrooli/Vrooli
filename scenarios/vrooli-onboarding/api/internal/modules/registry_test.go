package modules_test

import (
	"fmt"
	"strings"
	"testing"

	authconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/auth/authv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/modules"
)

// Both directions matter. For example, AccountService is in the support
// descriptor and HeldCopyService belongs to Data Backup Manager. The browser
// login adapter has no place in the operator catalog.
func TestProtoConnectParity(t *testing.T) {
	if err := validateProtoConnectParity(modules.AllEndpoints(), modules.AllProtoFiles()); err != nil {
		t.Fatal(err)
	}
}

func TestProtoConnectParityHasTeeth(t *testing.T) {
	endpoints := modules.AllEndpoints()
	if err := validateProtoConnectParity(endpoints[:len(endpoints)-1], modules.AllProtoFiles()); err == nil {
		t.Fatal("expected a missing endpoint descriptor to fail proto parity")
	}
	withLogin := append(endpoints, module.EndpointDescriptor{Path: authconnect.AuthServiceLoginProcedure})
	if err := validateProtoConnectParity(withLogin, modules.AllProtoFiles()); err == nil {
		t.Fatal("expected an extra browser login procedure to fail operator parity")
	}
}

func validateProtoConnectParity(endpoints []module.EndpointDescriptor, protoFiles []modules.ProtoFileEntry) error {
	byPath := make(map[string]int, len(endpoints))
	for _, endpoint := range endpoints {
		byPath[endpoint.Path]++
	}
	for _, entry := range protoFiles {
		services := entry.File.Services()
		if services.Len() == 0 {
			return fmt.Errorf("module %q: proto file declares no services", entry.Module)
		}
		for i := 0; i < services.Len(); i++ {
			service := services.Get(i)
			for j := 0; j < service.Methods().Len(); j++ {
				method := service.Methods().Get(j)
				want := fmt.Sprintf("/%s/%s", service.FullName(), method.Name())
				if byPath[want] != 1 {
					return fmt.Errorf("module %q: missing or duplicate descriptor for %s", entry.Module, want)
				}
				delete(byPath, want)
			}
		}
	}
	for path := range byPath {
		if strings.HasPrefix(path, "/vrooli.") {
			return fmt.Errorf("operator endpoint %s has no registered service method", path)
		}
	}
	return nil
}
