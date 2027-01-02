package domains

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	credentialsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials"
	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	glossaryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/glossary"
	hostv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	operatorinputsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs"
	operatorstatev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorstate"
	permissionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/permissions"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/readiness"
	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	supportv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support"
	"google.golang.org/protobuf/reflect/protoreflect"
	accountdomain "vrooli-onboarding/cli/domains/account"
	computersdomain "vrooli-onboarding/cli/domains/computers"
	credentialsdomain "vrooli-onboarding/cli/domains/credentials"
	handoffdomain "vrooli-onboarding/cli/domains/handoff"
	hostdomain "vrooli-onboarding/cli/domains/host"
	jobdomain "vrooli-onboarding/cli/domains/job"
	keysdomain "vrooli-onboarding/cli/domains/keys"
	librarydomain "vrooli-onboarding/cli/domains/library"
	operatordomain "vrooli-onboarding/cli/domains/operator"
	permissionsdomain "vrooli-onboarding/cli/domains/permissions"
	readinessdomain "vrooli-onboarding/cli/domains/readiness"
	setupdomain "vrooli-onboarding/cli/domains/setup"
)

// LoadManifestGroups is the one CLI registration point. It builds the
// command tree from manifest bindings and uses cli-core's descriptor-backed
// primitives for every Connect method. The map is keyed by manifest group;
// groups that combine methods from several services use one combined binding
// set, while the manifest remains the source of command names and arguments.
func LoadManifestGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.CommandGroup, []cliapp.SubcommandGroup, error) {
	parsedManifest, err := cliapp.ParseManifest(manifest)
	if err != nil {
		return nil, nil, err
	}
	groups := []struct {
		name     string
		services []serviceSpec
		// handlers are the commands that say more than their answer, by binding.
		handlers map[string]cliapp.PrimitiveHandler
	}{
		{"library", []serviceSpec{
			{string(libraryv1.File_vrooli_onboarding_v1_library_library_proto.Services().Get(0).FullName()), readMap("GetOverview", "ListApps", "GetApp", "ListParts", "PlanChange", "GetChange", "ListChanges")},
			{string(housev1.File_vrooli_onboarding_v1_house_house_proto.Services().Get(0).FullName()), readMap("GetHouse")},
		}, librarydomain.ManifestHandlers(core)},
		{"keys", []serviceSpec{{string(keysv1.File_vrooli_onboarding_v1_keys_keys_proto.Services().Get(0).FullName()), readMap("ListKeys")}}, keysdomain.ManifestHandlers(core)},
		{"setup", []serviceSpec{
			{string(setupv1.File_vrooli_onboarding_v1_setup_setup_proto.Services().Get(0).FullName()), readMap("GetSetup", "ListWants", "PlanSetup", "ExportSetup", "GetRecovery", "GetLeaving")},
			{string(libraryv1.File_vrooli_onboarding_v1_library_library_proto.Services().Get(0).FullName()), readMap()},
		}, setupdomain.ManifestHandlers(core)},
		{"job", []serviceSpec{{string(firstjobv1.File_vrooli_onboarding_v1_firstjob_firstjob_proto.Services().Get(0).FullName()), readMap("GetJobForm", "GetJobRun", "ListRepeats")}}, jobdomain.ManifestHandlers(core)},
		{"computers", []serviceSpec{{string(computersv1.File_vrooli_onboarding_v1_computers_computers_proto.Services().ByName("ComputersService").FullName()), readMap("ListComputers", "ListKnocks", "ListWaiting", "PlanMove", "GetMove", "ListNearby", "GetAsk")}}, computersdomain.ManifestHandlers(core)},
		{"support", []serviceSpec{{string(supportv1.File_vrooli_onboarding_v1_support_support_proto.Services().ByName("SupportService").FullName()), readMap("GetSupport")}}, accountdomain.ManifestHandlers(core)},
		{"account", []serviceSpec{{string(supportv1.File_vrooli_onboarding_v1_support_support_proto.Services().ByName("AccountService").FullName()), readMap("GetAccount", "GetSignIn")}}, accountdomain.ManifestHandlers(core)},
		{"glossary", []serviceSpec{{string(glossaryv1.File_vrooli_onboarding_v1_glossary_glossary_proto.Services().Get(0).FullName()), readMap("SearchGlossary", "SearchConfiguration")}}, nil},
		{"readiness", []serviceSpec{{string(readinessv1.File_vrooli_onboarding_v1_readiness_readiness_proto.Services().Get(0).FullName()), readMap("GetReadiness")}}, readinessdomain.ManifestHandlers(core)},
		{"operator", []serviceSpec{
			{string(operatorstatev1.File_vrooli_onboarding_v1_operatorstate_operatorstate_proto.Services().Get(0).FullName()), readMap("GetOperatorState")},
			{string(operatorinputsv1.File_vrooli_onboarding_v1_operatorinputs_operatorinputs_proto.Services().Get(0).FullName()), readMap("ListOperatorInputs")},
			{string(readinessv1.File_vrooli_onboarding_v1_readiness_readiness_proto.Services().Get(0).FullName()), readMap("GetReadiness")},
		}, operatordomain.ManifestHandlers(core)},
		{"permissions", []serviceSpec{{string(permissionsv1.File_vrooli_onboarding_v1_permissions_permissions_proto.Services().Get(0).FullName()), readMap("ListPermissions", "ReadPermission", "WritePermission")}}, permissionsdomain.ManifestHandlers(core)},
		{"credentials", []serviceSpec{{string(credentialsv1.File_vrooli_onboarding_v1_credentials_credentials_proto.Services().Get(0).FullName()), readMap("DiagnoseCredentials")}}, credentialsdomain.ManifestHandlers(core)},
		{"handoff", []serviceSpec{{string(selectionv1.File_vrooli_onboarding_v1_selection_selection_proto.Services().Get(0).FullName()), readMap("GetHandoff")}}, handoffdomain.ManifestHandlers(core)},
		{"host", []serviceSpec{{string(hostv1.File_vrooli_onboarding_v1_host_host_proto.Services().Get(0).FullName()), readMap("ListHostRequirements")}}, hostdomain.ManifestHandlers(core)},
	}

	var commandGroups []cliapp.CommandGroup
	var subcommandGroups []cliapp.SubcommandGroup
	for _, group := range groups {
		loaded, err := loadGroup(core, manifest, group.name, group.services, group.handlers)
		if err != nil {
			return nil, nil, err
		}
		manifestGroup := parsedManifest.FindGroup(group.name)
		if manifestGroup == nil {
			return nil, nil, fmt.Errorf("cli manifest %q: group %q disappeared during loading", parsedManifest.Name, group.name)
		}
		if manifestGroup.Flat {
			commandGroups = append(commandGroups, cliapp.CommandGroup{Title: group.name, Commands: loaded.Subcommands})
		} else {
			subcommandGroups = append(subcommandGroups, loaded)
		}
	}
	return commandGroups, subcommandGroups, nil
}

type serviceSpec struct {
	fqn   string
	reads map[string]bool
}

func readMap(names ...string) map[string]bool {
	result := make(map[string]bool, len(names))
	for _, name := range names {
		result[name] = true
	}
	return result
}

func loadGroup(core *cliapp.ScenarioApp, manifest []byte, groupName string, services []serviceSpec, extra map[string]cliapp.PrimitiveHandler) (cliapp.SubcommandGroup, error) {
	bindings := make(map[string]cliapp.PrimitiveHandler)
	for _, service := range services {
		available, err := cliapp.ProtoPrimitiveBindingsWithOperational(core, protoreflect.FullName(service.fqn), cliapp.ProtoBindingOptions{}, service.reads, operationalMethods(service.fqn))
		if err != nil {
			return cliapp.SubcommandGroup{}, err
		}
		for key, handler := range available {
			bindings[key] = handler
		}
	}
	for key, handler := range extra {
		bindings[key] = handler
	}
	selected, err := selectGroupBindings(manifest, groupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, err
	}
	return cliapp.LoadFromManifestPrimitives(manifest, groupName, selected)
}

func operationalMethods(service string) map[string]bool {
	result := map[string]bool{}
	switch service {
	case string(readinessv1.File_vrooli_onboarding_v1_readiness_readiness_proto.Services().Get(0).FullName()):
		result["GetReadiness"] = true
	case string(credentialsv1.File_vrooli_onboarding_v1_credentials_credentials_proto.Services().Get(0).FullName()):
		result["DiagnoseCredentials"] = true
	}
	return result
}

func selectGroupBindings(raw []byte, groupName string, available map[string]cliapp.PrimitiveHandler) (map[string]cliapp.PrimitiveHandler, error) {
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		return nil, err
	}
	group := manifest.FindGroup(groupName)
	if group == nil {
		return nil, fmt.Errorf("cli manifest %q: group %q not found", manifest.Name, groupName)
	}
	selected := make(map[string]cliapp.PrimitiveHandler)
	for _, command := range group.Commands {
		key := command.Binding.BindingKey()
		if command.Binding.Kind == "local" {
			key = command.Binding.Handler
			if key == "" {
				key = command.Name
			}
		} else if command.Binding.Kind != "connect-rpc" {
			return nil, fmt.Errorf("cli manifest %q: group %q command %q uses unsupported %s binding", manifest.Name, groupName, command.Name, command.Binding.Kind)
		}
		handler, ok := available[key]
		if !ok {
			return nil, fmt.Errorf("cli manifest %q: group %q command %q references unavailable binding %s", manifest.Name, groupName, command.Name, key)
		}
		selected[key] = handler
	}
	return selected, nil
}
