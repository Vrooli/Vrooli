package rental

import (
	"cmp"
	"fmt"
	"strings"

	"compute-manager/cli/internal/amount"

	"github.com/vrooli/cli-core/cliapp"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

var actions = map[string]string{
	"rent": "rent", "change_end": "change the end", "keep": "keep it on", "end_now": "end", "end_after_tasks": "end after its tasks",
	"stay": "stay on", "park": "park", "bring_back": "bring back", "move_to_smaller": "move to a smaller one", "delete_leftover": "delete a leftover",
	"change_rounds": "change when it rents again",
}

func action(c *rentalv1.Change) string {
	if c == nil {
		return "change"
	}
	m := c.ProtoReflect()
	if set := m.WhichOneof(m.Descriptor().Oneofs().ByName("action")); set != nil {
		return actions[string(set.Name())]
	}
	return "change"
}

func state(s rentalv1.OperationState) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(s.String(), "OPERATION_STATE_"), "_", " "))
}

func line(o *rentalv1.Operation) string {
	parts := []string{o.GetId(), action(o.GetChange())}
	if o.GetComputerId() != "" {
		parts = append(parts, o.GetComputerId())
	}
	return strings.Join(append(parts, state(o.GetState())), " · ")
}

func describe(o *rentalv1.Operation) []string {
	out := []string{line(o)}
	if o.GetReason() != "" {
		out = append(out, o.GetReason())
	}
	for _, s := range o.GetSteps() {
		step := strings.ReplaceAll(s.GetKind(), "_", " ") + " · " + s.GetState()
		if s.GetDetail() != "" {
			step += " · " + s.GetDetail()
		}
		out = append(out, step)
	}
	if o.GetNextBest() != nil {
		out = append(out, "The next best is "+offer(o.GetNextBest()))
	}
	return out
}

func applyReport(_ cliapp.OperationContext, response *rentalv1.ApplyChangeResponse) cliapp.MutationReport {
	o := response.GetOperation()
	return cliapp.MutationReport{Result: describe(o), NextCommand: []string{"compute-manager rental operation " + o.GetId()}}
}

func operationsReport(_ cliapp.OperationContext, response *rentalv1.ListOperationsResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("%d operation(s).", len(response.GetOperations()))}, ResultsHeading: "Operations"}
	for _, o := range response.GetOperations() {
		text := line(o)
		if o.GetReason() != "" {
			text += " · " + o.GetReason()
		}
		report.Results = append(report.Results, text)
	}
	return report
}

func operationReport(_ cliapp.OperationContext, response *rentalv1.GetOperationResponse) cliapp.OperationalReport {
	return cliapp.OperationalReport{Status: describe(response.GetOperation())}
}

func cancelReport(_ cliapp.OperationContext, response *rentalv1.CancelOperationResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: describe(response.GetOperation())}
}

func answerReport(_ cliapp.OperationContext, response *rentalv1.AnswerRequestResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: describe(response.GetOperation())}
}

func proof(r *rentalv1.Receipt) string {
	if r.GetReallyGone() && len(r.GetFiles().GetDisks()) > 0 {
		return "everything it rented is really gone, and what you attached yourself stays"
	}
	if r.GetReallyGone() {
		return "really gone"
	}
	return "not everything is confirmed gone, and it may still charge"
}

func cost(r *rentalv1.Receipt) string {
	text := amount.Text(r.GetCost())
	if r.GetCost() != nil && r.GetBasis() != sharedv1.Basis_BASIS_UNSPECIFIED {
		text += " (" + strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(r.GetBasis().String(), "BASIS_"), "_", " ")) + ")"
	}
	return text
}

func endedReport(_ cliapp.OperationContext, response *rentalv1.ListEndedResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("%d ended computer(s).", len(response.GetReceipts()))}, ResultsHeading: "Receipts"}
	for _, r := range response.GetReceipts() {
		report.Results = append(report.Results, strings.Join([]string{r.GetRentalId(), r.GetComputerName(), r.GetProviderName(), "ended " + when(r.GetEndedAt()), cost(r), proof(r)}, " · "))
	}
	return report
}

func receiptReport(_ cliapp.OperationContext, response *rentalv1.GetReceiptResponse) cliapp.OperationalReport {
	r := response.GetReceipt()
	out := []string{fmt.Sprintf("%s at %s, from %s.", r.GetComputerName(), r.GetProviderName(), when(r.GetStartedAt()))}
	if r.GetEndedAt() == nil {
		out = append(out, "It has not ended.")
	} else {
		out = append(out, "Ended "+when(r.GetEndedAt())+" by "+strings.ReplaceAll(r.GetEndedBy(), "_", " ")+".")
	}
	out = append(out, "Cost "+cost(r)+".", strings.ToUpper(proof(r)[:1])+proof(r)[1:]+".")
	for _, g := range r.GetGone() {
		text := g.GetKind() + " " + g.GetProviderResourceId() + " · "
		if g.GetConfirmedGoneAt() == nil {
			text += "not confirmed gone"
		} else {
			text += "gone " + when(g.GetConfirmedGoneAt()) + ", confirmed by " + g.GetConfirmedBy()
		}
		out = append(out, text)
	}
	f := r.GetFiles()
	if f.GetState() != "" && f.GetState() != "none" {
		line := strings.TrimSpace("Files " + f.GetState() + " " + f.GetPlace())
		if len(f.GetFolders()) > 0 {
			line += ", from " + strings.Join(f.GetFolders(), ", ")
		}
		out = append(out, line+".")
	}
	if f.GetReason() != "" {
		out = append(out, f.GetReason())
	}
	if len(f.GetLeftOut()) > 0 {
		out = append(out, "Never copied: "+leftOut(f.GetLeftOut())+".")
	}
	if disks := f.GetDisks(); len(disks) > 0 {
		var names []string
		for _, d := range disks {
			name := cmp.Or(d.GetName(), d.GetId())
			if d.GetMonthly() != nil {
				name += " (" + amount.Text(d.GetMonthly()) + " a month)"
			}
			names = append(names, name)
		}
		out = append(out, "You attached these yourself. They stay at the provider, still cost money there, and cannot be copied yet: "+strings.Join(names, ", ")+".")
	}
	return cliapp.OperationalReport{Status: out}
}

var partsLeftOut = map[string]string{"home": "the rest of the home folder", "programs": "installed programs", "databases": "databases", "system": "system folders", "added_disks": "added disks"}

func leftOut(parts []string) string {
	named := make([]string, 0, len(parts))
	for _, part := range parts {
		if name := partsLeftOut[part]; name != "" {
			part = name
		}
		named = append(named, part)
	}
	return strings.Join(named, ", ")
}

// filesPlan says what becomes of a rental's files when it ends.
func filesPlan(p *computersv1.FilesPlan) []string {
	var out []string
	switch p.GetWhat() {
	case "copy":
		line := "Keeps a copy of " + strings.Join(p.GetFolders(), ", ")
		if p.GetPlace() != "" {
			line += " on " + p.GetPlace()
		}
		if p.Bytes != nil {
			line += fmt.Sprintf(", now %.1f GB", float64(p.GetBytes())/1e9)
		}
		if p.GetStartsAt() != nil {
			line += ", from " + when(p.GetStartsAt())
		}
		out = append(out, line+".", "Not in the copy: "+leftOut(p.GetLeftOut())+".")
	case "erase":
		out = append(out, "Keeps no copy: its files are erased when it ends.")
	case "lost":
		out = append(out, "Its files are lost when it ends.")
	default:
		return nil
	}
	if p.GetRiskDetail() != "" {
		out = append(out, "The copy may not be made: "+strings.TrimSuffix(p.GetRiskDetail(), ".")+".")
	}
	if p.GetEnoughUntil() != nil {
		out = append(out, "An end at "+when(p.GetEnoughUntil())+" is long enough.")
	}
	if off := p.GetWhileOff(); p.GetWhat() == "copy" && off != nil {
		switch off.GetWhere() {
		case "lost":
			line := "If this computer is off then, its files are lost"
			if off.GetReason() != "" {
				line += ": " + off.GetReason()
			}
			out = append(out, line+".")
		default:
			line := "If this computer is off then, they wait on " + off.GetPlace()
			if off.GetPerDay() != nil {
				line += ", for " + amount.Text(off.GetPerDay()) + " a day"
			}
			out = append(out, line+".")
		}
	}
	return out
}
