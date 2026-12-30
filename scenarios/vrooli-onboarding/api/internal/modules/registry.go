// Package modules is the static registry used by runtime mounting and
// endpoint generation. Domain constructors remain responsible for their live
// dependencies; this registry owns only the public descriptor lists.
package modules

import (
	accountH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/account"
	applyH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/apply"
	backupH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/backup"
	computersH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/computers"
	credentialsH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/credentials"
	firstjobH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/firstjob"
	fullsetupH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/fullsetup"
	gitsourceH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/gitsource"
	glossaryH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/glossary"
	handoffH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/handoff"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/health"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/heldcopy"
	hostH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/host"
	houseH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/house"
	keysH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/keys"
	libraryH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/library"
	managedH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/managed"
	operatorinputsH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/operatorinputs"
	operatorstateH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/operatorstate"
	permissionsH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/permissions"
	readinessH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/readiness"
	releasecheckH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/releasecheck"
	setupH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/setup"
	supportH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/support"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"

	apidb "github.com/vrooli/api-core/database"
	heldcopyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	applyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/apply"
	backupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/backup"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	credentialsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials"
	firstjobv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/firstjob"
	gitsourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource"
	glossaryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/glossary"
	hostv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	operatorinputsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs"
	operatorstatev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorstate"
	permissionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/permissions"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/readiness"
	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/selection"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	supportv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type ProtoFileEntry struct {
	Module string
	File   protoreflect.FileDescriptor
}

func AllEndpoints() []module.EndpointDescriptor {
	result := append(append([]module.EndpointDescriptor(nil), health.Endpoints...), operatorinputsH.Endpoints...)
	result = append(result, readinessH.Endpoints...)
	result = append(result, applyH.Endpoints...)
	result = append(result, handoffH.Endpoints...)
	result = append(result, credentialsH.Endpoints...)
	result = append(result, hostH.Endpoints...)
	result = append(result, managedH.Endpoints...)
	result = append(result, fullsetupH.Endpoints...)
	result = append(result, releasecheckH.Endpoints...)
	result = append(result, backupH.Endpoints...)
	result = append(result, operatorstateH.Endpoints...)
	result = append(result, permissionsH.Endpoints...)
	result = append(result, libraryH.Endpoints...)
	result = append(result, gitsourceH.Endpoints...)
	result = append(result, houseH.Endpoints...)
	result = append(result, keysH.Endpoints...)
	result = append(result, supportH.Endpoints...)
	result = append(result, accountH.Endpoints...)
	result = append(result, setupH.Endpoints...)
	result = append(result, firstjobH.Endpoints...)
	result = append(result, computersH.Endpoints...)
	result = append(result, computersH.LiveEndpoints...)
	result = append(result, computersH.MovingEndpoints...)
	result = append(result, heldcopy.Endpoints...)
	return append(result, glossaryH.Endpoints...)
}

func AllProtoFiles() []ProtoFileEntry {
	return []ProtoFileEntry{
		{Module: "heldcopy", File: heldcopyv1.File_data_backup_manager_v1_heldcopy_heldcopy_proto},
		{Module: "library", File: libraryv1.File_vrooli_onboarding_v1_library_library_proto},
		{Module: "keys", File: keysv1.File_vrooli_onboarding_v1_keys_keys_proto},
		{Module: "house", File: housev1.File_vrooli_onboarding_v1_house_house_proto},
		{Module: "setup", File: setupv1.File_vrooli_onboarding_v1_setup_setup_proto},
		{Module: "firstjob", File: firstjobv1.File_vrooli_onboarding_v1_firstjob_firstjob_proto},
		{Module: "live-changes", File: livechangev1.File_live_change_v1_change_feed_proto},
		{Module: "computers", File: computersv1.File_vrooli_onboarding_v1_computers_computers_proto},
		{Module: "support", File: supportv1.File_vrooli_onboarding_v1_support_support_proto},
		{Module: "operatorinputs", File: operatorinputsv1.File_vrooli_onboarding_v1_operatorinputs_operatorinputs_proto},
		{Module: "readiness", File: readinessv1.File_vrooli_onboarding_v1_readiness_readiness_proto},
		{Module: "apply", File: applyv1.File_vrooli_onboarding_v1_apply_apply_proto},
		{Module: "handoff", File: selectionv1.File_vrooli_onboarding_v1_selection_selection_proto},
		{Module: "credentials", File: credentialsv1.File_vrooli_onboarding_v1_credentials_credentials_proto},
		{Module: "host", File: hostv1.File_vrooli_onboarding_v1_host_host_proto},
		{Module: "managed", File: managedv1.File_vrooli_onboarding_v1_managed_managed_proto},
		{Module: "backup", File: backupv1.File_vrooli_onboarding_v1_backup_backup_proto},
		{Module: "operatorstate", File: operatorstatev1.File_vrooli_onboarding_v1_operatorstate_operatorstate_proto},
		{Module: "permissions", File: permissionsv1.File_vrooli_onboarding_v1_permissions_permissions_proto},
		{Module: "glossary", File: glossaryv1.File_vrooli_onboarding_v1_glossary_glossary_proto},
		{Module: "gitsource", File: gitsourcev1.File_vrooli_onboarding_v1_gitsource_gitsource_proto},
	}
}

func AllSchemas() []apidb.SchemaProvider {
	return []apidb.SchemaProvider{apidb.SchemaProviderFunc(health.Schema)}
}
