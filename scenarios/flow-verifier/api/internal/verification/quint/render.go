package quint

import (
	"fmt"
	"strings"

	"flow-verifier/internal/flows/kinds/temporal/contract"
	"flow-verifier/internal/flows/kinds/temporal/model"
)

type productRender struct {
	Definitions      string
	ApplyAssignments string
}

const TransitionTableRun = GeneratedCheckTransitionTable

func Render(flow model.Flow) string {
	useTaggedRecords := usesTaggedRecords(flow)
	stateTags := make([]string, 0, len(flow.States))
	for _, state := range flow.States {
		stateTags = append(stateTags, state.Quint)
	}
	eventTags := make([]string, 0, len(flow.Events))
	for _, event := range flow.Events {
		eventTags = append(eventTags, event.Quint)
	}

	transitionClauses := make([]string, 0)
	validClauses := make([]string, 0)
	for _, t := range flow.Matrix.Rows() {
		to := quintState(flow, t.To)
		if !t.WantError {
			validClauses = append(validClauses, fmt.Sprintf("(%s and %s)", stateMatches(flow, "s", t.From), eventMatches(flow, "e", t.Event)))
			if t.From != t.To {
				transitionClauses = append(transitionClauses, fmt.Sprintf("    else if (%s and %s) %s", stateMatches(flow, "s", t.From), eventMatches(flow, "e", t.Event), to))
			}
		}
	}
	if len(transitionClauses) > 0 {
		transitionClauses[0] = strings.Replace(transitionClauses[0], "else if", "if", 1)
		transitionClauses = append(transitionClauses, "    else s")
	}

	rows := flow.Matrix.Rows()
	transitionAssertions := make([]string, 0, len(rows))
	for i, t := range rows {
		from := quintState(flow, t.From)
		event := quintEvent(flow, t.Event)
		expectation := fmt.Sprintf("isValid(%s, %s) and %s", from, event, stateMatches(flow, "nextStatus("+from+", "+event+")", t.To))
		if t.WantError {
			expectation = fmt.Sprintf("not(isValid(%s, %s)) and %s", from, event, stateMatches(flow, "nextStatus("+from+", "+event+")", t.To))
		}
		if i == 0 {
			transitionAssertions = append(transitionAssertions, fmt.Sprintf("    assert(%s)", expectation))
		} else {
			transitionAssertions = append(transitionAssertions, fmt.Sprintf("      .then(assert(%s))", expectation))
		}
	}

	terminalStates := make([]string, 0)
	for _, state := range flow.States {
		if state.Terminal {
			terminalStates = append(terminalStates, state.Quint)
		}
	}
	terminalClosure := "true"
	if len(terminalStates) > 0 {
		clauses := make([]string, 0, len(terminalStates))
		for _, state := range terminalStates {
			events := make([]string, 0, len(eventTags))
			for _, event := range flow.Events {
				stateID := stateIDByQuint(flow, state)
				events = append(events, stateMatches(flow, "nextStatus("+quintState(flow, stateID)+", "+quintEvent(flow, event.ID)+")", stateID))
			}
			clauses = append(clauses, fmt.Sprintf("(not(%s) or (%s))", stateMatches(flow, "status", stateIDByQuint(flow, state)), strings.Join(events, " and ")))
		}
		terminalClosure = strings.Join(clauses, " and\n    ")
	}

	customInvariants := make([]string, 0)
	builtins := map[string]bool{
		"TypeOK": true, "TerminalClosure": true, "IllegalTransitionsPreserveState": true,
	}
	for _, invariant := range flow.Invariants {
		if builtins[invariant.Quint] {
			continue
		}
		expr := invariant.Expression
		if expr == "" {
			expr = "true"
		}
		customInvariants = append(customInvariants, fmt.Sprintf("\n  val %s =\n    %s", invariant.Quint, expr))
	}
	productDecls, productInit, productUpdates, productTypeOK, productInvariants, productChecks := renderProduct(flow)

	statusType, eventType := "type Status = | "+strings.Join(stateTags, " | "), "type Event = | "+strings.Join(eventTags, " | ")
	if useTaggedRecords {
		statusType, eventType = "type Status = { tag: str }", "type Event = { tag: str }"
	}
	typeOKStatus, typeOKEvent := "status.in(Set("+strings.Join(stateTags, ", ")+"))", "event.in(Set("+strings.Join(eventTags, ", ")+"))"
	if useTaggedRecords {
		typeOKStatus, typeOKEvent = "status.tag.in(Set("+quoted(stateTags)+"))", "event.tag.in(Set("+quoted(eventTags)+"))"
	}
	illegalPreservation := "nextStatus(status, event) == status"
	if useTaggedRecords {
		illegalPreservation = "nextStatus(status, event).tag == status.tag"
	}
	body := fmt.Sprintf(`%smodule %s {
  %s
  %s

  var status: Status
  var event: Event
  var rejected: bool
%s

  pure def isValid(s: Status, e: Event): bool =
    %s

  pure def nextStatus(s: Status, e: Event): Status =
%s

%s

  action init = all {
    status' = %s,
    event' = %s,
    rejected' = false,
%s
  }

  action apply(e: Event): bool = all {
    event' = e,
    status' = nextStatus(status, e),
    rejected' = not(isValid(status, e)),
%s
  }

  action step = any {
%s
  }

  val TypeOK = %s and
    %s%s

  val TerminalClosure =
    %s

  val IllegalTransitionsPreserveState =
    not(rejected) or %s

%s

%s

  run %s = {
%s
  }
%s
}

`,
		Header(flow),
		flow.Model.Module,
		statusType,
		eventType,
		productDecls,
		joinOrFalse(validClauses),
		joinOrSelf(transitionClauses),
		productUpdates.Definitions,
		quintState(flow, flow.Initial.ID),
		quintEvent(flow, flow.Events[0].ID),
		productInit,
		productUpdates.ApplyAssignments,
		joinEventApplies(flow),
		typeOKStatus,
		typeOKEvent,
		productTypeOK,
		terminalClosure,
		illegalPreservation,
		strings.Join(customInvariants, ""),
		productInvariants,
		TransitionTableRun,
		strings.Join(transitionAssertions, "\n"),
		productChecks,
	)
	return strings.TrimRight(body, "\n") + "\n"
}

func renderProduct(flow model.Flow) (declarations, initAssignments string, updates productRender, typeOK, invariants, checks string) {
	if flow.Product == nil {
		return "", "", productRender{}, "", "", ""
	}
	p := flow.Product
	var decl, init, defs, assignments strings.Builder
	for _, variable := range p.Variables {
		values := make([]string, 0, len(variable.Values))
		for _, value := range variable.Values {
			values = append(values, value.Quint)
		}
		fmt.Fprintf(&decl, "  type %s = | %s\n  var %s: %s\n", productType(variable), strings.Join(values, " | "), variable.Quint, productType(variable))
		fmt.Fprintf(&init, "    %s' = %s,\n", variable.Quint, productValue(variable, p.Initial[variable.ID]))
		valuesIn := make([]string, 0, len(p.Variables)+2)
		valuesIn = append(valuesIn, "stateTag: str", "eventTag: str")
		for _, other := range p.Variables {
			valuesIn = append(valuesIn, other.Quint+": "+productType(other))
		}
		fmt.Fprintf(&defs, "  pure def next%s(%s): %s =\n", pascal(variable.ID), strings.Join(valuesIn, ", "), productType(variable))
		clauses := make([]string, 0)
		for _, transition := range p.Transitions {
			conditions := []string{
				fmt.Sprintf("stateTag == %q", stateTag(flow, transition.FromStatus)),
				fmt.Sprintf("eventTag == %q", eventTag(flow, transition.Event)),
			}
			for _, other := range p.Variables {
				conditions = append(conditions, other.Quint+" == "+productValue(other, transition.From[other.ID]))
			}
			clauses = append(clauses, fmt.Sprintf("(%s) %s", strings.Join(conditions, " and "), productValue(variable, transition.To[variable.ID])))
		}
		for i, clause := range clauses {
			predicate, result, _ := strings.Cut(strings.TrimPrefix(clause, "("), ") ")
			if i == 0 {
				fmt.Fprintf(&defs, "    if (%s) %s\n", predicate, result)
			} else {
				fmt.Fprintf(&defs, "    else if (%s) %s\n", predicate, result)
			}
		}
		if len(clauses) > 0 {
			defs.WriteString("    else " + variable.Quint + "\n")
		} else {
			defs.WriteString("    " + variable.Quint + "\n")
		}
		args := []string{"status.tag", "e.tag"}
		for _, other := range p.Variables {
			args = append(args, other.Quint)
		}
		fmt.Fprintf(&assignments, "    %s' = next%s(%s),\n", variable.Quint, pascal(variable.ID), strings.Join(args, ", "))
	}
	var typeChecks []string
	for _, variable := range p.Variables {
		values := make([]string, 0, len(variable.Values))
		for _, value := range variable.Values {
			values = append(values, value.Quint)
		}
		typeChecks = append(typeChecks, variable.Quint+".in(Set("+strings.Join(values, ", ")+"))")
	}
	var invariantBody strings.Builder
	for _, invariant := range p.Invariants {
		fmt.Fprintf(&invariantBody, "\n  val %s =\n    %s\n", invariant.Quint, invariant.Expression)
	}
	var traceChecks strings.Builder
	for i, trace := range p.Traces {
		if i > 0 {
			traceChecks.WriteString("\n\n")
		}
		fmt.Fprintf(&traceChecks, "  run productTrace%s = {\n", pascal(trace.Name))
		status, tuple := trace.InitialStatus, trace.Initial
		for j, step := range trace.Steps {
			parts := []string{stateMatches(flow, "nextStatus("+quintState(flow, status)+", "+quintEvent(flow, step.Event)+")", step.WantStatus)}
			for _, variable := range p.Variables {
				args := []string{
					fmt.Sprintf("%q", stateTag(flow, status)),
					fmt.Sprintf("%q", eventTag(flow, step.Event)),
				}
				for _, input := range p.Variables {
					args = append(args, productValue(input, tuple[input.ID]))
				}
				parts = append(parts, "next"+pascal(variable.ID)+"("+strings.Join(args, ", ")+") == "+productValue(variable, step.State[variable.ID]))
			}
			if step.WantError {
				parts = append([]string{"not(isValid(" + quintState(flow, status) + ", " + quintEvent(flow, step.Event) + "))"}, parts...)
			}
			if j == 0 {
				fmt.Fprintf(&traceChecks, "    assert(%s)\n", strings.Join(parts, " and "))
			} else {
				fmt.Fprintf(&traceChecks, "      .then(assert(%s))\n", strings.Join(parts, " and "))
			}
			status, tuple = step.WantStatus, step.State
		}
		traceChecks.WriteString("  }")
	}
	typeOK = " and\n    " + strings.Join(typeChecks, " and\n    ")
	return decl.String(), init.String(), productRender{Definitions: defs.String(), ApplyAssignments: assignments.String()}, typeOK, invariantBody.String(), "\n\n" + traceChecks.String()
}

func productType(variable contract.ProductVariable) string { return pascal(variable.ID) + "Domain" }

func usesTaggedRecords(flow model.Flow) bool {
	return flow.Product != nil || len(flow.States) > 2 || len(flow.Events) > 2
}

func quoted(values []string) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = fmt.Sprintf("%q", value)
	}
	return strings.Join(parts, ", ")
}

func stateMatches(flow model.Flow, expression, id string) string {
	if usesTaggedRecords(flow) {
		return fmt.Sprintf("%s.tag == %q", expression, stateTag(flow, id))
	}
	return fmt.Sprintf("%s == %s", expression, quintState(flow, id))
}

func eventMatches(flow model.Flow, expression, id string) string {
	if usesTaggedRecords(flow) {
		return fmt.Sprintf("%s.tag == %q", expression, eventTag(flow, id))
	}
	return fmt.Sprintf("%s == %s", expression, quintEvent(flow, id))
}

func stateIDByQuint(flow model.Flow, quintName string) string {
	for _, state := range flow.States {
		if state.Quint == quintName {
			return state.ID
		}
	}
	return quintName
}

func productValue(variable contract.ProductVariable, id string) string {
	for _, value := range variable.Values {
		if value.ID == id {
			return value.Quint
		}
	}
	return id
}

func pascal(value string) string {
	var out strings.Builder
	upper := true
	for _, r := range value {
		if r == '_' || r == '-' || r == ' ' {
			upper = true
			continue
		}
		if upper {
			r = []rune(strings.ToUpper(string(r)))[0]
			upper = false
		}
		out.WriteRune(r)
	}
	return out.String()
}

func Header(flow model.Flow) string {
	return fmt.Sprintf("// Code generated by flow-verifier from %s; DO NOT EDIT.\n", flow.ContractPath)
}

func joinOrFalse(values []string) string {
	if len(values) == 0 {
		return "false"
	}
	return strings.Join(values, " or\n    ")
}

func joinOrSelf(values []string) string {
	if len(values) == 0 {
		return "    s"
	}
	return strings.Join(values, "\n")
}

func joinEventApplies(flow model.Flow) string {
	lines := make([]string, 0, len(flow.Events))
	for _, event := range flow.Events {
		lines = append(lines, "    apply("+quintEvent(flow, event.ID)+"),")
	}
	return strings.Join(lines, "\n")
}

func quintState(flow model.Flow, id string) string {
	if state, ok := flow.StateByID[id]; ok {
		if usesTaggedRecords(flow) {
			return fmt.Sprintf(`{tag: %q}`, state.Quint)
		}
		return state.Quint
	}
	return id
}

func stateTag(flow model.Flow, id string) string {
	if state, ok := flow.StateByID[id]; ok {
		return state.Quint
	}
	for _, state := range flow.States {
		if state.Quint == id {
			return state.Quint
		}
	}
	return id
}

func quintEvent(flow model.Flow, id string) string {
	if event, ok := flow.EventByID[id]; ok {
		if usesTaggedRecords(flow) {
			return fmt.Sprintf(`{tag: %q}`, event.Quint)
		}
		return event.Quint
	}
	return id
}

func eventTag(flow model.Flow, id string) string {
	if event, ok := flow.EventByID[id]; ok {
		return event.Quint
	}
	for _, event := range flow.Events {
		if event.Quint == id {
			return event.Quint
		}
	}
	return id
}
