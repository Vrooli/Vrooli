package access

import (
	"tunnel-manager/handlers"
	"tunnel-manager/handlers/prototime"
	internalaccess "tunnel-manager/internal/access"

	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
)

func reportToProto(r internalaccess.Report) *accessv1.AuditAccessResponse {
	counts := r.Counts()
	out := &accessv1.AuditAccessResponse{
		CheckedAt:      prototime.OptionalTimestamp(r.CheckedAt),
		Findings:       make([]*accessv1.AddressFinding, 0, len(r.Findings)),
		AsksCount:      handlers.Int32(counts.Asks),
		OpenCount:      handlers.Int32(counts.Open),
		NotKnownCount:  handlers.Int32(counts.NotKnown),
		WouldOpenCount: handlers.Int32(counts.WouldBeOpen),

		OpenToSomeCount: handlers.Int32(counts.OpenToSome),
	}
	for _, f := range r.Findings {
		out.Findings = append(out.Findings, findingToProto(f))
	}
	return out
}

func findingToProto(f internalaccess.Finding) *accessv1.AddressFinding {
	out := &accessv1.AddressFinding{
		Hostname:   f.Address.Host,
		Scenario:   f.Address.Scenario,
		Published:  f.Address.Published,
		InManifest: f.Address.InManifest,
		State:      stateToProto(f.State),
		Detail:     f.Detail,
		Proven:     f.Proven,
		Setup:      &accessv1.SetupSignal{State: stateToProto(f.Setup.State), Detail: f.Setup.Detail},
	}
	if app := f.Setup.Application; app != nil {
		out.Setup.Application = applicationToProto(*app)
	}
	for _, p := range f.Setup.OpenPaths {
		out.Setup.OpenPaths = append(out.Setup.OpenPaths, &accessv1.OpenPath{
			Path: p.Path, Application: applicationToProto(p.Application), Reason: p.Reason,
		})
	}
	if f.Outside != nil {
		out.Outside = &accessv1.OutsideSignal{State: stateToProto(f.Outside.State), Proof: &accessv1.StrangerProof{
			Resolver: f.Outside.Proof.Resolver, Address: f.Outside.Proof.Address,
			Warp: f.Outside.Proof.Warp, Gateway: f.Outside.Proof.Gateway, Missing: f.Outside.Proof.Missing,
		}}
		for _, c := range f.Outside.Checks {
			out.Outside.Checks = append(out.Outside.Checks, checkToProto(c))
		}
	}
	if f.Public != nil {
		out.PublicPath = checkToProto(*f.Public)
	}
	if f.Declared != nil {
		out.DeclaredPublic = declarationToProto(*f.Declared)
	}
	if f.Closed != nil {
		out.Closure = closureToProto(*f.Closed)
	}
	return out
}

func applicationToProto(a internalaccess.AppliedApplication) *accessv1.AccessApplication {
	return &accessv1.AccessApplication{Id: a.ID, Name: a.Name, Address: a.Address, Own: a.Own, Policies: a.Policies}
}

func checkToProto(c internalaccess.Check) *accessv1.OutsideCheck {
	return &accessv1.OutsideCheck{
		Path: c.Path, State: stateToProto(c.State), Detail: c.Detail,
		Status: handlers.Int32(c.Status), Ray: c.Ray, LocalStatus: handlers.Int32(c.LocalStatus), SameAsLocal: c.SameAsLocal,
	}
}

func stateToProto(s internalaccess.State) accessv1.SignInState {
	switch s {
	case internalaccess.Asks:
		return accessv1.SignInState_SIGN_IN_STATE_ASKS
	case internalaccess.Open:
		return accessv1.SignInState_SIGN_IN_STATE_OPEN
	case internalaccess.OpenToSome:
		return accessv1.SignInState_SIGN_IN_STATE_OPEN_TO_SOME
	default:
		return accessv1.SignInState_SIGN_IN_STATE_NOT_KNOWN
	}
}

func declarationToProto(d internalaccess.Declaration) *accessv1.PublicDeclaration {
	return &accessv1.PublicDeclaration{Hostname: d.Host, Reason: d.Reason, DeclaredAt: prototime.OptionalTimestamp(d.DeclaredAt)}
}

func closureToProto(c internalaccess.Closure) *accessv1.Closure {
	return &accessv1.Closure{Hostname: c.Host, Reason: c.Reason, ComesBack: c.ComesBack, ClosedAt: prototime.OptionalTimestamp(c.ClosedAt)}
}

func savedToProto(s internalaccess.Saved) *accessv1.SavedApplication {
	return &accessv1.SavedApplication{
		Id:          s.ID,
		Application: &accessv1.AccessApplication{Id: s.Application.ID, Name: s.Application.Name, Address: s.Address, Own: s.Kind == internalaccess.SavedRemoved},
		Reason:      s.Reason,
		SavedAt:     prototime.OptionalTimestamp(s.SavedAt),
		RestoredAt:  prototime.OptionalTimestamp(s.RestoredAt),
	}
}

func stepToProto(s internalaccess.Step) *accessv1.RepairStep {
	out := &accessv1.RepairStep{Hostname: s.Host, Action: actions[s.Action], Outcome: outcomes[s.Outcome],
		Detail: s.Detail, SavedId: s.SavedID, AgainAt: prototime.OptionalTimestamp(s.AgainAt)}
	if s.Application != nil {
		out.Application = applicationToProto(*s.Application)
	}
	return out
}

var actions = map[internalaccess.Action]accessv1.RepairAction{
	internalaccess.RemoveApplication: accessv1.RepairAction_REPAIR_ACTION_REMOVE_APPLICATION,
	internalaccess.PutBackWildcard:   accessv1.RepairAction_REPAIR_ACTION_PUT_BACK_WILDCARD,
	internalaccess.CloseAddress:      accessv1.RepairAction_REPAIR_ACTION_CLOSE_ADDRESS,
	internalaccess.ReopenAddress:     accessv1.RepairAction_REPAIR_ACTION_REOPEN_ADDRESS,
}

var outcomes = map[internalaccess.Outcome]accessv1.RepairOutcome{
	internalaccess.Planned: accessv1.RepairOutcome_REPAIR_OUTCOME_PLANNED,
	internalaccess.Waiting: accessv1.RepairOutcome_REPAIR_OUTCOME_WAITING,
	internalaccess.Done:    accessv1.RepairOutcome_REPAIR_OUTCOME_DONE,
	internalaccess.Failed:  accessv1.RepairOutcome_REPAIR_OUTCOME_FAILED,
}

func historyToProto(h internalaccess.History) *accessv1.GetAccessHistoryResponse {
	out := &accessv1.GetAccessHistoryResponse{}
	if h.Last != nil {
		out.LastAudit = reportToProto(*h.Last)
	}
	for _, s := range h.Saved {
		out.Saved = append(out.Saved, savedToProto(s))
	}
	for _, c := range h.Closures {
		out.Closed = append(out.Closed, closureToProto(c))
	}
	for _, d := range h.Declarations {
		out.DeclaredPublic = append(out.DeclaredPublic, declarationToProto(d))
	}
	for _, e := range h.Events {
		event := &accessv1.AccessEvent{At: prototime.OptionalTimestamp(e.At), Hostname: e.Host, Text: e.Text}
		if e.Step != nil {
			event.Step = stepToProto(*e.Step)
		}
		out.Events = append(out.Events, event)
	}
	return out
}
