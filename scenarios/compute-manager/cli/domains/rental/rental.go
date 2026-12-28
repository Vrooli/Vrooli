// Package rental rents, changes and ends computers. Every change is shown
// first and happens only with apply.
package rental

import (
	signin "compute-manager/cli/domains/proof"

	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"compute-manager/cli/internal/amount"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
)

type handlers struct {
	client rentalconnect.RentalServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := signin.NewConnectHTTPClient(core)
	h := &handlers{client: rentalconnect.NewRentalServiceClient(httpClient, baseURL)}
	commands := map[string]cliapp.PrimitiveHandler{
		"RentalService.ListOffers":      cliapp.ProtoList(h.offers, offersReport),
		"RentalService.ReviewChange":    h.review(rent),
		"RentalService.ApplyChange":     cliapp.ProtoMutation(h.apply, applyReport),
		"RentalService.ListOperations":  cliapp.ProtoList(h.operations, operationsReport),
		"RentalService.GetOperation":    cliapp.ProtoOperational(h.operation, operationReport),
		"RentalService.CancelOperation": cliapp.ProtoMutation(h.cancel, cancelReport),
		"RentalService.AnswerRequest":   cliapp.ProtoMutation(h.answer, answerReport),
		"RentalService.ListEnded":       cliapp.ProtoList(h.ended, endedReport),
		"RentalService.GetReceipt":      cliapp.ProtoOperational(h.receipt, receiptReport),
	}
	// Every change is one call to the API, and each has its own command.
	for name, change := range changes {
		commands[name] = h.review(change)
	}
	return cliapp.LoadFromManifestPrimitives(manifest, "rental", commands)
}

func (h *handlers) review(change func(cliapp.OperationContext) (*rentalv1.Change, error)) cliapp.PrimitiveHandler {
	return cliapp.ProtoOperational(func(ctx cliapp.OperationContext) (*rentalv1.ReviewChangeResponse, error) {
		asked, err := change(ctx)
		if err != nil {
			return nil, err
		}
		response, err := h.client.ReviewChange(context.Background(), connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: asked}))
		if err != nil {
			return nil, cliapp.WrapAPIError("review the change", err, nil)
		}
		return response.Msg, nil
	}, reviewReport)
}

func (h *handlers) offers(ctx cliapp.OperationContext) (*rentalv1.ListOffersResponse, error) {
	request := &rentalv1.ListOffersRequest{Need: &rentalv1.Need{}, Keep: ctx.BoolFlag("keep"), IncludeUnconnected: ctx.BoolFlag("all")}
	var err error
	if request.Duration, err = length(ctx, "for"); err != nil {
		return nil, err
	}
	expected, err := length(ctx, "expected")
	if err != nil {
		return nil, err
	}
	most, err := length(ctx, "at-most")
	if err != nil {
		return nil, err
	}
	switch {
	case expected != nil && (request.Duration != nil || request.Keep), expected == nil && most != nil:
		return nil, errors.New("--expected prices it for tasks. It goes with --at-most, and not with --for or --keep")
	case expected != nil:
		request.ForTasks = &rentalv1.ForTasks{Expected: expected, AtMost: most}
	}
	if request.StartAt, err = moment(ctx, "start"); err != nil {
		return nil, err
	}
	if request.Need.Cores, err = number(ctx, "cores"); err != nil {
		return nil, err
	}
	for flag, field := range map[string]*int64{"memory": &request.Need.MemoryBytes, "graphics-memory": &request.Need.GpuMemoryBytes, "disk": &request.Need.DiskBytes} {
		gigabytes, err := number(ctx, flag)
		if err != nil {
			return nil, err
		}
		*field = int64(gigabytes * 1e9)
	}
	response, err := h.client.ListOffers(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("list offers", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) apply(ctx cliapp.OperationContext) (*rentalv1.ApplyChangeResponse, error) {
	response, err := h.client.ApplyChange(context.Background(), connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: ctx.Positional("digest"), IdempotencyKey: ctx.Flag("key")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("apply the change", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) operations(ctx cliapp.OperationContext) (*rentalv1.ListOperationsResponse, error) {
	response, err := h.client.ListOperations(context.Background(), connect.NewRequest(&rentalv1.ListOperationsRequest{Open: !ctx.BoolFlag("all"), ComputerId: ctx.Flag("computer")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list operations", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) operation(ctx cliapp.OperationContext) (*rentalv1.GetOperationResponse, error) {
	request := &rentalv1.GetOperationRequest{}
	id, key := ctx.Positional("id"), ctx.Flag("key")
	switch {
	case (id == "") == (key == ""):
		return nil, errors.New("give the operation's id, or --key with the key it was applied with")
	case id != "":
		request.Ref = &rentalv1.GetOperationRequest_Id{Id: id}
	default:
		request.Ref = &rentalv1.GetOperationRequest_IdempotencyKey{IdempotencyKey: key}
	}
	response, err := h.client.GetOperation(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("read the operation", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) cancel(ctx cliapp.OperationContext) (*rentalv1.CancelOperationResponse, error) {
	response, err := h.client.CancelOperation(context.Background(), connect.NewRequest(&rentalv1.CancelOperationRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("cancel the operation", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) answer(ctx cliapp.OperationContext) (*rentalv1.AnswerRequestResponse, error) {
	request := &rentalv1.AnswerRequestRequest{OperationId: ctx.Positional("id"), OfferId: ctx.Flag("offer")}
	switch ctx.Positional("answer") {
	case "approve":
		request.Approve = true
	case "decline":
		if request.OfferId != "" {
			return nil, errors.New("--offer goes with approve")
		}
	default:
		return nil, errors.New("the answer is approve or decline")
	}
	response, err := h.client.AnswerRequest(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("answer the request", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) ended(ctx cliapp.OperationContext) (*rentalv1.ListEndedResponse, error) {
	most := 20
	if raw := ctx.Flag("limit"); raw != "" {
		var err error
		if most, err = strconv.Atoi(raw); err != nil || most < 1 || most > 500 {
			return nil, errors.New("--limit is a whole number from 1 to 500")
		}
	}
	response, err := h.client.ListEnded(context.Background(), connect.NewRequest(&rentalv1.ListEndedRequest{Limit: int32(most)}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list ended computers", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) receipt(ctx cliapp.OperationContext) (*rentalv1.GetReceiptResponse, error) {
	response, err := h.client.GetReceipt(context.Background(), connect.NewRequest(&rentalv1.GetReceiptRequest{RentalId: strings.TrimPrefix(ctx.Positional("id"), "rental:")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read the receipt", err, nil)
	}
	return response.Msg, nil
}

func offersReport(_ cliapp.OperationContext, response *rentalv1.ListOffersResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("%d offer(s).", len(response.GetOffers()))}, ResultsHeading: "Offers"}
	for _, p := range response.GetProblems() {
		report.Summary = append(report.Summary, p.GetSource()+" "+p.GetReason())
	}
	for _, o := range response.GetOffers() {
		report.Results = append(report.Results, offer(o))
	}
	if len(response.GetOffers()) > 0 {
		report.RetrievalHints = []string{"compute-manager rental rent <offer> --for 2h shows the whole price and changes nothing."}
	}
	return report
}

func offer(o *rentalv1.Offer) string {
	// The id ends in the provider's own names for the place and the size.
	parts := []string{o.GetId(), o.GetName(), o.GetRegionName()}
	if disk := o.GetHardware().GetDiskBytes(); disk > 0 {
		parts = append(parts, fmt.Sprintf("%d GB disk", disk/1_000_000_000))
	}
	if hourly := o.GetPrice().GetHourly(); hourly != nil {
		parts = append(parts, amount.Text(hourly)+" an hour")
	}
	if monthly := o.GetPrice().GetMonthly(); monthly != nil {
		parts = append(parts, amount.Text(monthly)+" a month")
	}
	if o.GetAbout() != nil {
		parts = append(parts, fmt.Sprintf("about %s, at most %s", amount.Text(o.GetAbout()), amount.Text(o.GetAtMost())))
	}
	if gate := gates[o.GetGate()]; gate != "" {
		parts = append(parts, gate)
	} else if o.GetStock() == rentalv1.Stock_STOCK_UNKNOWN {
		parts = append(parts, "stock not known")
	}
	return strings.Join(parts, " · ")
}

var gates = map[rentalv1.Gate]string{
	rentalv1.Gate_GATE_NOT_CONNECTED:  "not connected",
	rentalv1.Gate_GATE_LOOK_ONLY:      "may only look here",
	rentalv1.Gate_GATE_KEY_REFUSED:    "the key is refused",
	rentalv1.Gate_GATE_NO_LIMIT_SET:   "no monthly limit is chosen",
	rentalv1.Gate_GATE_OVER_LIMIT:     "over the monthly limit",
	rentalv1.Gate_GATE_NO_CREDIT:      "not enough Vrooli credit",
	rentalv1.Gate_GATE_AGENT_MUST_ASK: "a person has to answer first",
	rentalv1.Gate_GATE_SOLD_OUT:       "sold out",
	rentalv1.Gate_GATE_CANNOT:         "not possible",
}

func reviewReport(_ cliapp.OperationContext, response *rentalv1.ReviewChangeResponse) cliapp.OperationalReport {
	r := response.GetReview()
	report := cliapp.OperationalReport{Status: []string{"Nothing has changed yet."}}
	say := func(line string) { report.Status = append(report.Status, line) }
	if r.GetAbout() != nil || r.GetAtMost() != nil {
		say(fmt.Sprintf("It adds about %s, at most %s.", amount.Text(r.GetAbout()), amount.Text(r.GetAtMost())))
	}
	if again := r.GetRounds(); len(again.GetAt()) > 0 {
		times := make([]string, 0, len(again.GetAt()))
		for _, at := range again.GetAt() {
			times = append(times, when(at))
		}
		say(fmt.Sprintf("After that it rents %d more time(s), at most %s each and %s together: %s.", len(times), amount.Text(again.GetAtMostEach()), amount.Text(again.GetAtMost()), strings.Join(times, ", ")))
	}
	if r.GetMonthly() != nil {
		say("The monthly bill changes by " + amount.Text(r.GetMonthly()) + ".")
	}
	if r.GetReadyAbout() != nil {
		say("Ready about " + when(r.GetReadyAbout()) + ".")
	}
	switch end, latest := r.GetEndsAt(), r.GetLatestEndAt(); {
	case end != nil && latest != nil && !end.AsTime().Equal(latest.AsTime()):
		say(fmt.Sprintf("Ends about %s, and no later than %s.", when(end), when(latest)))
	case latest != nil:
		say("Ends " + when(latest) + ".")
	case end != nil:
		say("Ends " + when(end) + ".")
	}
	if r.GetBackIn() != nil {
		say("Bringing it back takes about " + r.GetBackIn().AsDuration().String() + ".")
	}
	for _, c := range r.GetConsequences() {
		say(consequence(c))
	}
	for _, line := range filesPlan(r.GetFiles()) {
		say(line)
	}
	if l := r.GetLimit(); l.GetLimit() != nil {
		line := fmt.Sprintf("This month: %s of %s is spent or promised, and this adds up to %s.", amount.Text(l.GetDue()), amount.Text(l.GetLimit()), amount.Text(l.GetAdds()))
		if l.GetOverBy() != nil {
			line += " That is over by " + amount.Text(l.GetOverBy()) + "."
		}
		say(line)
	}
	ask := r.GetGate() == rentalv1.Gate_GATE_AGENT_MUST_ASK
	if r.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
		reason := r.GetGateReason()
		if reason == "" {
			reason = "It is " + gates[r.GetGate()] + "."
		}
		say(reason)
	}
	if r.GetDigest() == "" || r.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED && !ask {
		return report
	}
	next := "To do it, before "
	if ask {
		next = "To ask a person for it, before "
	}
	report.NextSteps = []string{fmt.Sprintf("%s%s: compute-manager rental apply %s --key %s", next, when(r.GetExpiresAt()), r.GetDigest(), rand.Text())}
	return report
}

var consequences = map[string]string{
	"task_ends": "Ends the task", "task_moves": "Moves the task", "task_waits": "Keeps waiting: the task", "website_offline": "Takes offline", "files_erased": "Erases the files of",
	"files_copied": "Copies the files of", "watcher_lost": "Nothing keeps watch without", "deployment_ends": "Ends the deployment", "only_while_on": "Only ends on time while this computer is on",
	"billed_by_full_hour": "Is charged by the full hour", "full_key_held": "The watcher holds a key that can do everything at", "keeps_charging": "Keeps charging",
	"tasks_unknown": "Not everything that runs there is known", "no_tasks": "No tasks run on this computer", "stays_yours": "Stays at the provider and goes on charging:", "price_unknown": "Costs an unknown amount, which the limit leaves out:",
	"task_stays": "Waits there until the computer is back: the task", "task_starts_over": "Runs now, and starts over when the computer is back: the task",
	"task_may_repeat": "Planned on that computer itself, so it may run twice: the task", "ends_without_tasks": "Ends again when it cannot take tasks after joining",
	"task_misses":     "Starts late if the computer is not back in time: the task",
	"traffic_extra":   "Heavy traffic may be charged on top, outside these figures, by",
	"address_changes": "Its address changes and is not kept:",
}

func consequence(c *rentalv1.Consequence) string {
	text := consequences[c.GetKind()]
	if c.GetKind() == "task_starts_over" && c.GetDestination() != "" {
		return "Runs now, and starts over on " + c.GetDestination() + ": the task " + c.GetSubject()
	}
	if text == "" {
		text = strings.ReplaceAll(c.GetKind(), "_", " ")
	}
	if c.GetSubject() != "" {
		text += " " + c.GetSubject()
	}
	if c.GetDestination() != "" {
		text += " to " + c.GetDestination()
	}
	if c.GetBytes() > 0 {
		text += fmt.Sprintf(", %.1f GB", float64(c.GetBytes())/1e9)
	}
	if c.GetTakes() != nil {
		text += ", about " + c.GetTakes().AsDuration().String()
	}
	if c.GetAt() != nil {
		text += " at " + when(c.GetAt())
	}
	if c.GetMonthly() != nil {
		text += ", " + amount.Text(c.GetMonthly()) + " a month"
	}
	return text + "."
}
