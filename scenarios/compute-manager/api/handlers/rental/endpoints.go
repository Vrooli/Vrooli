package rental

import (
	"compute-manager/internal/module"

	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "rental_list_offers", Path: rentalconnect.RentalServiceListOffersProcedure, Method: "POST", Summary: "List what can be rented now, best first", Category: "rental"},
	{ID: "rental_review_change", Path: rentalconnect.RentalServiceReviewChangeProcedure, Method: "POST", Summary: "Say what renting, a new end time, parking or ending costs and does. Nothing happens", Category: "rental"},
	{ID: "rental_apply_change", Path: rentalconnect.RentalServiceApplyChangeProcedure, Method: "POST", Summary: "Do exactly what was reviewed", Description: "An agent above its allowance gets an operation that waits for a person's answer.", Category: "rental", Request: &module.Schema{Type: "object", Properties: map[string]string{"digest": "string (required; from the review)", "idempotency_key": "string (required; the same for every retry of one press)"}}},
	{ID: "rental_get_operation", Path: rentalconnect.RentalServiceGetOperationProcedure, Method: "POST", Summary: "Read how far a change got, by its id or the key it was sent with", Category: "rental"},
	{ID: "rental_list_operations", Path: rentalconnect.RentalServiceListOperationsProcedure, Method: "POST", Summary: "List changes, newest first", Category: "rental"},
	{ID: "rental_cancel_operation", Path: rentalconnect.RentalServiceCancelOperationProcedure, Method: "POST", Summary: "Take back a held start or an unanswered request at no cost", Category: "rental"},
	{ID: "rental_answer_request", Path: rentalconnect.RentalServiceAnswerRequestProcedure, Method: "POST", Summary: "Approve or refuse what an agent asked to rent", Category: "rental"},
	{ID: "rental_list_ended", Path: rentalconnect.RentalServiceListEndedProcedure, Method: "POST", Summary: "List receipts of ended rentals, newest first", Category: "rental"},
	{ID: "rental_get_receipt", Path: rentalconnect.RentalServiceGetReceiptProcedure, Method: "POST", Summary: "Read what one rental cost and who confirmed that each part is gone", Category: "rental"},
	{ID: "rental_get_spend_costs", Path: rentalconnect.RentalServiceGetSpendCostsProcedure, Method: "POST", Summary: "Say what agents' paid changes really cost, for Treasury", Category: "rental"},
}
