package backup

import (
	"connectrpc.com/connect"
	backupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/backup/backup_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/workbackup"
)

// Module mounts WorkBackupService with mutation authorization.
func Module(service *workbackup.Service, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := []connect.Interceptor{authz.MutationInterceptor()}
	interceptors = append(interceptors, targetInterceptors...)
	path, handler := backupconnect.NewWorkBackupServiceHandler(NewConnectHandler(service), connect.WithInterceptors(interceptors...))
	return module.Connect("backup", path, handler, Endpoints)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "backup_get", Path: backupconnect.WorkBackupServiceGetWorkBackupProcedure, Method: "POST", Summary: "Read whether app work can be saved", Description: "Shows the backup app's places for a copy and whether app data exists. Changes nothing.", Category: "recovery"},
	{ID: "backup_plan", Path: backupconnect.WorkBackupServicePlanWorkBackupProcedure, Method: "POST", Summary: "Preview saving app work", Description: "Returns the exact app data item, backup place and manual plan for a copy. Creates no target, plan or run.", Category: "recovery"},
	{ID: "backup_start", Path: backupconnect.WorkBackupServiceStartWorkBackupProcedure, Method: "POST", Summary: "Save app work now", Description: "After an exact reviewed digest, registers the app data item and runs Data Backup Manager's existing manual backup plan. The same key returns the same run.", Category: "recovery"},
	{ID: "backup_run", Path: backupconnect.WorkBackupServiceGetWorkBackupRunProcedure, Method: "POST", Summary: "Check a backup run", Description: "Reads Data Backup Manager's run result and each item's saved, failed or blocked state.", Category: "recovery"},
	{ID: "backup_check_get", Path: backupconnect.WorkBackupServiceGetWorkBackupCheckProcedure, Method: "POST", Summary: "Read what was verified about a saved copy", Description: "Reads Data Backup Manager's freshness, successful verify restores and practice check state for the app-data item and place. Changes nothing.", Category: "recovery"},
	{ID: "backup_check_start", Path: backupconnect.WorkBackupServiceStartWorkBackupCheckProcedure, Method: "POST", Summary: "Check a saved app copy safely", Description: "After an exact reviewed plan digest, asks Data Backup Manager's existing practice restore to verify the newest saved copy in scratch. It never restores over live data; the same key returns the same check.", Category: "recovery"},
}
