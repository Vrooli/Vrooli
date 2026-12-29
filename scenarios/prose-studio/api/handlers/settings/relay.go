package settings

import (
	"context"
	"net/http"

	"github.com/vrooli/api-core/authn"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	costsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs/costs_v1connect"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

// Only inspection, planning and separately authenticated pairing are available.
// Paid applies and task submission stay at their owners.
var inspections = map[string][]string{
	"compute-manager": {
		computersconnect.ComputersServiceListComputersProcedure,
		computersconnect.ComputersServiceGetComputerProcedure,
		rentalconnect.RentalServiceListOffersProcedure,
		rentalconnect.RentalServiceReviewChangeProcedure,
		rentalconnect.RentalServiceGetOperationProcedure,
		rentalconnect.RentalServiceListOperationsProcedure,
		rentalconnect.RentalServiceListEndedProcedure,
		rentalconnect.RentalServiceGetReceiptProcedure,
		watchconnect.WatchServiceGetWatcherProcedure,
		costsconnect.CostsServiceGetMonthProcedure,
		accountsconnect.AccountsServiceListAccountsProcedure,
		accountsconnect.AccountsServiceGetLimitProcedure,
		accountsconnect.AccountsServiceListAgentAllowancesProcedure,
		activityconnect.ActivityServiceListActivityProcedure,
		activityconnect.ActivityServiceGetNoticesProcedure,
	},
	"vrooli-bridge": {
		pairingconnect.PairingServiceListPairingRequestsProcedure,
	},
	"system-monitor": {
		tasksconnect.TaskServiceListTasksProcedure,
		tasksconnect.TaskServiceGetTaskProcedure,
		tasksconnect.TaskServiceListKindsProcedure,
		tasksconnect.TaskServiceEstimateProcedure,
		tasksconnect.TaskServiceFindPlacesProcedure,
		tasksconnect.TaskServiceFindRentalChangeProcedure,
		tasksconnect.TaskServiceGetTrialProcedure,
	},
}

func (s service) relay(resolve func(context.Context, string) (string, error)) *authn.Relay {
	result := &authn.Relay{Auth: s.auth, Resolve: resolve, MayLook: func(r *http.Request) error {
		if !s.permitted(r, "prose-studio:read") {
			return authn.ErrHumanRequired
		}
		return nil
	}}
	for target, procedures := range inspections {
		for _, procedure := range procedures {
			result.Routes = append(result.Routes, authn.RelayRoute{Target: target, Procedure: procedure, Capability: target + ":read", Look: true})
		}
	}
	for _, procedure := range []string{pairingconnect.PairingServiceIssuePairingCodeProcedure, pairingconnect.PairingServiceApprovePairingProcedure} {
		result.Routes = append(result.Routes, authn.RelayRoute{Target: "vrooli-bridge", Procedure: procedure, Capability: "vrooli-bridge:write"})
	}
	return result
}
