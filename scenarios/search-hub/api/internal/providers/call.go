package providers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	aisearch "github.com/vrooli/ai-go/search"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
)

// RenderBody substitutes the {{query}}, {{limit}}, and {{type}} placeholders in
// a provider's body_template. {{query}} and {{type}} sit inside JSON string
// quotes in the template, so they are inserted as JSON-escaped *inner* strings
// (no surrounding quotes); {{limit}} is a bare integer. The result is validated
// as JSON so a malformed template surfaces to the caller as an error rather than
// a confusing downstream parse failure.
//
// Shared by the router fan-out (internal/routing) and the eval runner
// (internal/eval) so both reach a provider's registered endpoint identically —
// no per-domain copy of the placeholder contract.
func RenderBody(tmpl, query string, limit int32, typ string) (string, error) {
	return RenderBodyWithScope(tmpl, query, limit, typ, "")
}

var scenarioSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// resolveScenarioTemplate binds a single-catalog endpoint to a scenario.
// A descriptor may supply an explicit default for unscoped queries. Neither
// a path nor an invalid selector may silently search that default instead.
// Resolve before substituting any caller text, including literal braces.
func resolveScenarioTemplate(tmpl string, parsed aisearch.Scope) (string, error) {
	const prefix = "{{scenario_scope"
	_, suffix, ok := strings.Cut(tmpl, prefix)
	if !ok {
		return tmpl, nil
	}
	spec, tail, closed := strings.Cut(suffix, "}}")
	fallback := strings.TrimPrefix(spec, ":")
	if !closed || strings.Contains(tail, prefix) || (spec != "" && (fallback == spec || !scenarioSlug.MatchString(fallback))) {
		return "", fmt.Errorf("invalid scenario_scope template")
	}
	scenario := parsed.Value
	if parsed.Kind == aisearch.ScopeGlobal {
		scenario = fallback
	}
	if parsed.Kind == aisearch.ScopePath || !scenarioSlug.MatchString(scenario) {
		return "", fmt.Errorf("provider requires a scenario scope with a valid scenario slug")
	}
	return strings.Replace(tmpl, prefix+spec+"}}", scenario, 1), nil
}

// RenderBodyWithScope additionally substitutes {{scope}}, {{scope_kind}}, and
// {{scope_value}} for providers whose public search surface accepts scoped
// queries. Scope values use the shared corpus syntax:
// ""|"global"|"scenario:<id>"|"path:<prefix>".
func RenderBodyWithScope(tmpl, query string, limit int32, typ, scope string) (string, error) {
	if strings.TrimSpace(tmpl) == "" {
		return "", fmt.Errorf("empty body_template")
	}
	parsedScope, err := aisearch.ParseScope(scope)
	if err != nil {
		return "", err
	}
	tmpl, err = resolveScenarioTemplate(tmpl, parsedScope)
	if err != nil {
		return "", err
	}
	out := strings.NewReplacer(
		"{{query}}", jsonStringInner(query),
		"{{limit}}", strconv.FormatInt(int64(limit), 10),
		"{{type}}", jsonStringInner(typ),
		"{{scope}}", jsonStringInner(strings.TrimSpace(scope)),
		"{{scope_kind}}", jsonStringInner(string(parsedScope.Kind)),
		"{{scope_value}}", jsonStringInner(parsedScope.Value),
	).Replace(tmpl)
	if !json.Valid([]byte(out)) {
		return "", fmt.Errorf("rendered body is not valid JSON")
	}
	return out, nil
}

// jsonStringInner returns s JSON-escaped with the surrounding quotes stripped,
// so it can be dropped into a "{{placeholder}}" slot that already lives inside
// quotes in the template.
func jsonStringInner(s string) string {
	b, err := json.Marshal(s)
	if err != nil || len(b) < 2 {
		return ""
	}
	return string(b[1 : len(b)-1])
}

// HTTPMethod maps the descriptor's HttpMethod enum to a net/http verb,
// defaulting to POST (the dominant Connect/REST search shape).
func HTTPMethod(m registryv1.HttpMethod) string {
	if m == registryv1.HttpMethod_HTTP_METHOD_GET {
		return http.MethodGet
	}
	return http.MethodPost
}

// ApplyHeaders copies the descriptor's headers onto req, defaulting
// Content-Type to application/json when the descriptor omits it (every search
// endpoint the hub federates speaks JSON).
func ApplyHeaders(req *http.Request, headers map[string]string) {
	hasContentType := false
	for k, v := range headers {
		req.Header.Set(k, v)
		if strings.EqualFold(k, "Content-Type") {
			hasContentType = true
		}
	}
	if !hasContentType {
		req.Header.Set("Content-Type", "application/json")
	}
}
