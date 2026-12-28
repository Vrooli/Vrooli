package vps

import (
	"context"
	"encoding/json"
	"strings"

	"scenario-to-cloud/apphealth"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/execplan"
)

// RunningBuild reads which build a computer runs from its scenario status. It
// is the target's own record of what it started, so it is what the public name
// should answer with.
func RunningBuild(status []byte) string {
	var reply struct {
		Runtime struct {
			Build string `json:"build_identity"`
		} `json:"runtime"`
	}
	if json.Unmarshal(status, &reply) != nil {
		return ""
	}
	return strings.TrimSpace(reply.Runtime.Build)
}

// PublicQuestions lists every name a release serves and what should answer
// there. target is the computer that serves them, and running says which build
// of an app it runs.
func PublicQuestions(spec domain.EdgeSpec, target, healthPath string, running func(app string) string) []apphealth.Question {
	var out []apphealth.Question
	seen, builds := map[string]bool{}, map[string]string{}
	for _, route := range spec.Routes {
		host := strings.ToLower(strings.TrimSpace(route.Host))
		if host == "" || seen[host] {
			continue
		}
		seen[host] = true
		app, _, _ := strings.Cut(route.ListenerID, "/")
		if app == "" {
			app = spec.ScenarioID
		}
		if _, asked := builds[app]; !asked {
			builds[app] = running(app)
		}
		path := domain.DefaultHealthPath
		if strings.EqualFold(host, strings.TrimSpace(spec.Domain)) {
			path = healthPath
		}
		out = append(out, apphealth.Question{Name: host, Path: path, App: app, Build: builds[app], Target: target})
	}
	for _, alias := range spec.RedirectHosts {
		alias = strings.ToLower(strings.TrimSpace(alias))
		if alias == "" || seen[alias] {
			continue
		}
		seen[alias] = true
		out = append(out, apphealth.Question{Name: alias, Path: healthPath, App: spec.ScenarioID, LeadsTo: strings.TrimSpace(spec.Domain), Target: target})
	}
	return out
}

// publicQuestions reads the names from the route this plan applied. A plan
// that leaves the route alone serves its domain as it was.
func (e *executor) publicQuestions(ctx context.Context, action execplan.Action, healthPath string) ([]apphealth.Question, error) {
	name := strings.TrimSpace(action.Inputs["domain"])
	app := e.manifest.Scenario.ID
	spec := domain.EdgeSpec{ScenarioID: app, Domain: name, Routes: []domain.EdgeRoute{{Host: name, ListenerID: app + "/ui"}}}
	if e.plan != nil {
		for _, other := range e.plan.Actions {
			if other.OwnerOperation == execplan.OpEdgeRouteApply {
				applied, err := EdgeSpecFor(e.commandContext(), other.Inputs)
				if err != nil {
					return nil, err
				}
				spec = applied
			}
		}
	}
	return PublicQuestions(spec, strings.TrimSpace(action.Inputs["host"]), healthPath, func(app string) string {
		tc := readOnly(action.ID+".running."+app, "scenario status", []string{app}, verbTimeout(action.ID))
		// Without an answer the release stays unknown, which is what the step
		// then says. It never counts as the right one.
		_, res, _ := e.invoke(ctx, tc)
		return RunningBuild([]byte(res.Stdout))
	}), nil
}
