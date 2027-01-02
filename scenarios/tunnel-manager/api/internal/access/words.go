package access

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ruleKind is what is known about one kind of condition: whom it reaches, the
// field that holds what it names, and the words for it.
type ruleKind struct {
	reach reach
	field string
	words string
}

var ruleKinds = map[string]ruleKind{
	"everyone": {everybody, "", "everyone"},
	"group":    {unclearWho, "id", "the group %s"},

	"ip":              {byPlace, "ip", "whoever comes from the network %s"},
	"ip_list":         {byPlace, "id", "whoever comes from the network list %s"},
	"geo":             {byPlace, "country_code", "whoever comes from the country %s"},
	"device_posture":  {byPlace, "integration_uid", "whoever has a device that passes the check %s"},
	"user_risk_score": {byPlace, "", "whoever has a certain risk score"},

	"email":                   {byProof, "email", "%s"},
	"email_domain":            {byProof, "domain", "everyone with an address at %s"},
	"email_list":              {byProof, "id", "the address list %s"},
	"login_method":            {byProof, "id", "everyone who signs in by the method %s"},
	"auth_method":             {byProof, "auth_method", "everyone who signs in with %s"},
	"auth_context":            {byProof, "id", "a sign-in in the context %s"},
	"azureAD":                 {byProof, "id", "the Azure group %s"},
	"github-organization":     {byProof, "name", "the GitHub organization %s"},
	"gsuite":                  {byProof, "email", "the Google Workspace group %s"},
	"okta":                    {byProof, "name", "the Okta group %s"},
	"saml":                    {byProof, "attribute_value", "a SAML sign-in with %s"},
	"oidc":                    {byProof, "claim_value", "an OIDC sign-in with %s"},
	"service_token":           {byProof, "token_id", "programs with the service token %s"},
	"any_valid_service_token": {byProof, "", "programs with any service token of the account"},
	"certificate":             {byProof, "", "whoever shows a valid certificate"},
	"common_name":             {byProof, "common_name", "whoever shows the certificate %s"},
	"linked_app_token":        {byProof, "app_uid", "programs signed in through the application %s"},
}

func ruleValue(kind string, body json.RawMessage) string {
	field := ruleKinds[kind].field
	if field == "" {
		return ""
	}
	var fields map[string]any
	if json.Unmarshal(body, &fields) != nil {
		return ""
	}
	value, _ := fields[field].(string)
	return value
}

// inWords says each policy of an application in one sentence.
func inWords(app Application, groups map[string]Policy) []string {
	if !app.PoliciesRead {
		return []string{"Its policies couldn't be read."}
	}
	if len(app.Policies) == 0 {
		return []string{"No policy, so nobody gets in."}
	}
	out := make([]string, 0, len(app.Policies))
	for _, p := range app.Policies {
		out = append(out, policyInWords(p, groups))
	}
	return out
}

func policyInWords(p Policy, groups map[string]Policy) string {
	lead := decisionLabel(p.Decision)
	return fmt.Sprintf("%s: %s.", lead, whoInWords(p, groups, 0))
}

func decisionLabel(decision string) string {
	switch decision {
	case "bypass":
		return "No sign-in or access log"
	case "non_identity":
		return "Access without a personal sign-in"
	case "allow":
		return "Allowed after sign-in"
	case "deny":
		return "Blocked"
	default:
		return fmt.Sprintf("Unknown policy action %q", decision)
	}
}

func whoInWords(p Policy, groups map[string]Policy, depth int) string {
	who := "nobody"
	if len(p.Include) > 0 {
		who = rulesInWords(p.Include, " or ", groups, depth)
	}
	if len(p.Require) > 0 {
		who += "; required too: " + rulesInWords(p.Require, " and ", groups, depth)
	}
	if len(p.Exclude) > 0 {
		who += "; except " + rulesInWords(p.Exclude, " or ", groups, depth)
	}
	return who
}

func rulesInWords(rules []Rule, between string, groups map[string]Policy, depth int) string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		kind, known := ruleKinds[r.Kind]
		switch {
		case !known:
			out = append(out, fmt.Sprintf("a rule of the kind %q", r.Kind))
		case r.Kind == "group":
			group, read := groups[r.Value]
			if !read || depth >= maxGroupDepth {
				out = append(out, fmt.Sprintf("the group %s, which couldn't be read", r.Value))
				continue
			}
			out = append(out, fmt.Sprintf("the group %q (%s)", group.Name, whoInWords(group, groups, depth+1)))
		case strings.Contains(kind.words, "%s"):
			value := r.Value
			if value == "" {
				value = "(not named)"
			}
			out = append(out, fmt.Sprintf(kind.words, value))
		default:
			out = append(out, kind.words)
		}
	}
	return strings.Join(out, between)
}
