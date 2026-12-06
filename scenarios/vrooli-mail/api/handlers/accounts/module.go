package accounts

import (
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts/accounts_v1connect"
	"time"
	domain "vrooli-mail/internal/accounts"
	"vrooli-mail/internal/mailbox"
	"vrooli-mail/internal/module"
	"vrooli-mail/internal/settings"
)

// Module exposes account operations under their separate authority checks.
func Module(db *database.RoutedDB) module.Module {
	return ModuleWithBindingResolver(db, nil)
}

// ModuleWithBindingResolver requires a live Hub binding on each granted read.
// A nil resolver fails closed until a service credential is configured.
func ModuleWithBindingResolver(db *database.RoutedDB, resolver domain.BindingResolver) module.Module {
	return ModuleWithSync(db, resolver, nil)
}

func ModuleWithSync(db *database.RoutedDB, resolver domain.BindingResolver, sync *mailbox.Service, verifiers ...domain.PrimarySenderVerifier) module.Module {
	return ModuleWithPolicy(db, resolver, sync, domain.BindingAwareGrants{Local: domain.NewSQLGrantReader(db), DB: db, Bindings: resolver}, verifiers...)
}

func ModuleWithPolicy(db *database.RoutedDB, resolver domain.BindingResolver, sync *mailbox.Service, grants domain.BindingAwareGrants, verifiers ...domain.PrimarySenderVerifier) module.Module {
	repo := domain.NewSQLRepository(db)
	authority := VerifiedAuthority{Grants: grants}
	registrar := &domain.Registrar{DB: db, Bindings: resolver, Now: time.Now}
	var verifier domain.PrimarySenderVerifier
	if len(verifiers) > 0 {
		verifier = verifiers[0]
	}
	manager := &domain.SendGrantManager{DB: db, Bindings: resolver, Verifier: verifier, Now: time.Now}
	draftManager := &domain.DraftGrantManager{DB: db, Bindings: resolver, Now: time.Now}
	background := &domain.BackgroundGrantManager{DB: db, Bindings: resolver, Now: time.Now}
	path, handler := accountsconnect.NewAccountsServiceHandler(NewHandler(repo, authority).WithRegistrar(registrar).WithSync(sync).WithSendGrants(manager).WithDraftGrants(draftManager).WithBackgroundGrants(background).WithSettings(settings.Service{Repository: grants.Settings}))
	return module.Module{
		Name:      "accounts",
		Mount:     func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) },
		Endpoints: Endpoints,
	}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "accounts_get_access_settings", Path: accountsconnect.AccountsServiceGetAccessSettingsProcedure, Method: "POST", Summary: "Get agent access settings", Description: "Read installation-wide Mail agent access settings.", Category: "accounts"},
	{ID: "accounts_update_access_settings", Path: accountsconnect.AccountsServiceUpdateAccessSettingsProcedure, Method: "POST", Summary: "Update agent access settings", Description: "A verified independent owner updates Mail agent access using a revision check.", Category: "accounts"},
	{ID: "accounts_grant_background", Path: accountsconnect.AccountsServiceGrantBackgroundProcedure, Method: "POST", Summary: "Grant background account authority", Description: "Records an owner-approved bounded standing grant; it does not start background work.", Category: "accounts"},
	{ID: "accounts_revoke_background", Path: accountsconnect.AccountsServiceRevokeBackgroundProcedure, Method: "POST", Summary: "Revoke background account authority", Description: "Revokes all owner-approved background grants for an account.", Category: "accounts"},
	{ID: "accounts_recovery_list", Path: accountsconnect.AccountsServiceListRecoveryAccountsProcedure, Method: "POST", Summary: "List account recovery metadata", Description: "An independent owner lists local account and binding IDs without asserting that bindings are live.", Category: "accounts"},
	{ID: "accounts_renew_read", Path: accountsconnect.AccountsServiceRenewReadGrantProcedure, Method: "POST", Summary: "Renew account read authority", Description: "An independent owner renews their own bounded read grant with a current Hub binding.", Category: "accounts"},
	{ID: "accounts_grant_draft", Path: accountsconnect.AccountsServiceGrantDraftProcedure, Method: "POST", Summary: "Grant account draft authority", Description: "An independent owner grants themselves bounded draft access.", Category: "accounts"},
	{ID: "accounts_revoke_draft", Path: accountsconnect.AccountsServiceRevokeDraftProcedure, Method: "POST", Summary: "Revoke account draft authority", Description: "An independent owner revokes their own draft access.", Category: "accounts"},
	{ID: "accounts_grant_send", Path: accountsconnect.AccountsServiceGrantSendProcedure, Method: "POST", Summary: "Grant account send authority", Description: "An independent owner grants themselves bounded access and confirms the primary sender.", Category: "accounts"},
	{ID: "accounts_revoke_send", Path: accountsconnect.AccountsServiceRevokeSendProcedure, Method: "POST", Summary: "Revoke account send authority", Description: "An independent owner revokes their own send access.", Category: "accounts"},
	{ID: "accounts_sync_start", Path: accountsconnect.AccountsServiceStartSyncProcedure, Method: "POST", Summary: "Start mailbox sync", Description: "Starts an explicitly selected full or incremental sync.", Category: "accounts"},
	{ID: "accounts_sync_advance", Path: accountsconnect.AccountsServiceAdvanceSyncProcedure, Method: "POST", Summary: "Advance mailbox sync", Description: "Processes one bounded synchronization step.", Category: "accounts"},
	{ID: "accounts_sync_status", Path: accountsconnect.AccountsServiceGetSyncStatusProcedure, Method: "POST", Summary: "Get mailbox sync status", Description: "Reads authorized synchronization progress.", Category: "accounts"},
	{ID: "accounts_register", Path: accountsconnect.AccountsServiceRegisterAccountProcedure, Method: "POST", Summary: "Register a connected mailbox", Description: "Registers a current Hub binding with an explicit bounded read grant.", Category: "accounts"},
	{ID: "accounts_rebind", Path: accountsconnect.AccountsServiceRebindAccountProcedure, Method: "POST", Summary: "Reconnect a mailbox", Description: "Replaces a mailbox binding and invalidates its previous grants.", Category: "accounts"},
	{ID: "accounts_list", Path: accountsconnect.AccountsServiceListAccountsProcedure, Method: "POST", Summary: "List permitted mail accounts", Description: "Lists accounts covered by the caller's current object grants.", Category: "accounts"},
	{ID: "accounts_get", Path: accountsconnect.AccountsServiceGetAccountProcedure, Method: "POST", Summary: "Get a permitted mail account", Description: "Reads one account when the caller has an account-specific grant.", Category: "accounts"},
}
