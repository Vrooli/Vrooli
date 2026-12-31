package permissionpolicy

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

// WS-32 increment 2: the trusted local-agent default for local git work.
// Staging and committing are local and reversible, so a verified local agent
// does them without asking; publishing and history rewrite stay refused. This
// pins the projected resource document the coding-agent resources consume.
func TestLocalGitIsAllowedByDefaultAndPublishingStaysDenied(t *testing.T) {
	revision, err := Load(ResolvePath())
	if err != nil {
		t.Fatalf("Load repository permission catalog: %v", err)
	}
	document, err := revision.Catalog().ResourceDocument("user")
	if err != nil {
		t.Fatalf("ResourceDocument: %v", err)
	}
	actionByPattern := map[string]string{}
	for _, rule := range document.Rules {
		actionByPattern[rule.Matcher.Pattern] = rule.Action
	}
	for pattern, want := range map[string]string{
		"git add*":                     "allow",
		"git commit*":                  "allow",
		"git commit --amend*":          "deny",
		"git commit*--amend*":          "deny",
		"git push*":                    "deny",
		"git push --force*":            "deny",
		"git push -f*":                 "deny",
		"git rebase*":                  "deny",
		"git reset --hard*":            "deny",
		"git filter-branch*":           "deny",
		"git branch -D*":               "deny",
		"git branch --delete --force*": "deny",
		"git reset --merge*":           "deny",
		"git clean -f*":                "deny",
		"git checkout .*":              "deny",
		"git checkout -- .*":           "deny",
		"git restore .*":               "deny",
		"git revert*":                  "deny",
		"git stash*":                   "deny",
		"git worktree add*":            "deny",
	} {
		if got := actionByPattern[pattern]; got != want {
			t.Fatalf("projected git rule %q = %q, want %q", pattern, got, want)
		}
	}
}

// TestProjectedGitPolicyDeniesAmendUnderLastMatchWins pins the correctness
// property the catalog cannot express by pattern text alone: the coding-agent
// resource writes permission.bash keys alphabetically and OpenCode resolves the
// rules last-match-wins, so `git commit --amend*` would be shadowed by the
// `git commit*` allow (space 0x20 < '*' 0x2A). The projected document must
// still resolve every amend form to deny and leave plain commits allowed.
func TestProjectedGitPolicyDeniesAmendUnderLastMatchWins(t *testing.T) {
	revision, err := Load(ResolvePath())
	if err != nil {
		t.Fatalf("Load repository permission catalog: %v", err)
	}
	document, err := revision.Catalog().ResourceDocument("user")
	if err != nil {
		t.Fatalf("ResourceDocument: %v", err)
	}
	// Mirror the resource adapter: keys are written alphabetically, and OpenCode
	// scans them in that order with the last match winning.
	rules := make([]ResourceRule, len(document.Rules))
	copy(rules, document.Rules)
	sort.Slice(rules, func(i, j int) bool { return rules[i].Matcher.Pattern < rules[j].Matcher.Pattern })
	resolve := func(command string) string {
		action := "ask" // OpenCode's default when no rule matches
		for _, rule := range rules {
			if opencodeGlobMatch(command, rule.Matcher.Pattern) {
				action = rule.Action
			}
		}
		return action
	}
	for command, want := range map[string]string{
		"git add .":                    "allow",
		"git commit":                   "allow",
		"git commit -m fix":            "allow",
		"git commit -am fix":           "allow",
		"git push":                     "deny",
		"git push --force":             "deny",
		"git commit --amend":           "deny",
		"git commit --amend --no-edit": "deny",
		"git commit --no-edit --amend": "deny",
		"git commit -a --amend":        "deny",
	} {
		if got := resolve(command); got != want {
			t.Errorf("resolved %q = %q, want %q", command, got, want)
		}
	}
}

// opencodeGlobMatch mirrors OpenCode's documented permission wildcard: `*`
// matches zero or more characters (including spaces), `?` matches one
// character, every other character is literal, and the whole string must match.
func opencodeGlobMatch(command, pattern string) bool {
	var b strings.Builder
	b.WriteString("^")
	for _, r := range pattern {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	matched, err := regexp.MatchString(b.String(), command)
	return err == nil && matched
}
