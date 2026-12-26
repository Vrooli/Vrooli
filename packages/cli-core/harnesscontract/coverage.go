package harnesscontract

import (
	"sort"
	"strings"
)

// validateCoverage keeps exclusions reviewable: each needs a real method, a
// path, and a reason, and one endpoint may only be excluded once.
func (c *Contract) validateCoverage() []string {
	var problems []string
	seen := map[string]bool{}
	for _, exclusion := range c.Coverage.Exclusions {
		method := strings.ToUpper(strings.TrimSpace(exclusion.Method))
		path := strings.TrimSpace(exclusion.Path)
		switch method {
		case "GET", "POST", "PUT", "PATCH", "DELETE":
		default:
			problems = append(problems, "coverage exclusion has an invalid method")
		}
		if !strings.HasPrefix(path, "/") {
			problems = append(problems, "coverage exclusion path must start with /")
		}
		if strings.TrimSpace(exclusion.Reason) == "" {
			problems = append(problems, "coverage exclusion requires a reason")
		}
		key := method + " " + path
		if seen[key] {
			problems = append(problems, "coverage exclusion is duplicated: "+key)
		}
		seen[key] = true
	}
	return problems
}

// APIOperation is one HTTP method and path from the harness's API surface.
type APIOperation struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// TransportCoverage compares what the contract binds with what the harness
// actually exposes. Missing bindings are drift: the contract claims a request
// the API no longer has. Unmodeled mutating operations are coverage debt: the
// harness can do something the contract does not describe.
type TransportCoverage struct {
	Modeled           int                 `json:"modeled"`
	Missing           []APIOperation      `json:"missing,omitempty"`
	Unmodeled         []APIOperation      `json:"unmodeled,omitempty"`
	Excluded          []CoverageExclusion `json:"excluded,omitempty"`
	UnmodeledReadOnly int                 `json:"unmodeled_read_only,omitempty"`
	Pass              bool                `json:"pass"`
}

// TransportCoverage evaluates the contract against an OpenAPI paths map. The
// map values are the methods the spec declares for that path.
func (c *Contract) TransportCoverage(spec map[string][]string) TransportCoverage {
	bindings := map[string]map[string]bool{}
	add := func(method, path string) {
		method = strings.ToUpper(strings.TrimSpace(method))
		path = strings.TrimSpace(path)
		if method == "" || path == "" {
			return
		}
		if bindings[path] == nil {
			bindings[path] = map[string]bool{}
		}
		bindings[path][method] = true
	}
	for _, operation := range c.Controls.Operations {
		binding := operation.Transport
		if !binding.Supported {
			continue
		}
		add(binding.Method, binding.Path)
		if binding.CreateSession {
			add("POST", binding.CreatePath)
		}
	}
	modeled := 0
	for _, methods := range bindings {
		modeled += len(methods)
	}
	excluded := map[string]CoverageExclusion{}
	for _, exclusion := range c.Coverage.Exclusions {
		key := strings.ToUpper(strings.TrimSpace(exclusion.Method)) + " " + strings.TrimSpace(exclusion.Path)
		excluded[key] = exclusion
	}
	coverage := TransportCoverage{Modeled: modeled, Pass: true}
	for path, methods := range bindings {
		available := map[string]bool{}
		for _, method := range spec[path] {
			available[strings.ToUpper(strings.TrimSpace(method))] = true
		}
		for method := range methods {
			if !available[method] {
				coverage.Missing = append(coverage.Missing, APIOperation{Method: method, Path: path})
			}
		}
	}
	sortOperations(coverage.Missing)
	if len(coverage.Missing) > 0 {
		coverage.Pass = false
	}
	for path, methods := range spec {
		for _, method := range methods {
			method = strings.ToUpper(strings.TrimSpace(method))
			if method == "" || method == "GET" || method == "HEAD" || method == "OPTIONS" {
				if method == "GET" && !bindings[path][method] {
					coverage.UnmodeledReadOnly++
				}
				continue
			}
			if bindings[path][method] {
				continue
			}
			if exclusion, ok := excluded[method+" "+path]; ok {
				coverage.Excluded = append(coverage.Excluded, exclusion)
				continue
			}
			coverage.Unmodeled = append(coverage.Unmodeled, APIOperation{Method: method, Path: path})
		}
	}
	sortOperations(coverage.Unmodeled)
	sort.Slice(coverage.Excluded, func(i, j int) bool {
		if coverage.Excluded[i].Path != coverage.Excluded[j].Path {
			return coverage.Excluded[i].Path < coverage.Excluded[j].Path
		}
		return coverage.Excluded[i].Method < coverage.Excluded[j].Method
	})
	return coverage
}

func sortOperations(operations []APIOperation) {
	sort.Slice(operations, func(i, j int) bool {
		if operations[i].Path != operations[j].Path {
			return operations[i].Path < operations[j].Path
		}
		return operations[i].Method < operations[j].Method
	})
}
