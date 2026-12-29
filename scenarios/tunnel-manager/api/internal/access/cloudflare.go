package access

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"tunnel-manager/internal/httpc"
)

const (
	cloudflareAPI = "https://api.cloudflare.com/client/v4"
	pageSize      = 100
	// maxPages ends a listing that never says it is complete.
	maxPages     = 200
	maxBodyBytes = 16 << 20
)

// Credentials are what a read of the account needs.
type Credentials struct {
	Token     string
	AccountID string
}

// ErrNoCredentials says that Cloudflare isn't connected.
var ErrNoCredentials = errors.New("Cloudflare isn't connected")

// errNotThere says that Cloudflare doesn't have what was asked for.
var errNotThere = errors.New("Cloudflare doesn't have it (HTTP 404)")

// errForbidden says that the key lacks the permission for a request.
var errForbidden = errors.New("Cloudflare refused, because its key may not do this (HTTP 403)")

// CloudflareOptions wires the reader.
type CloudflareOptions struct {
	Doer httpc.Doer
	// Credentials is asked anew for each read, so a changed credential counts
	// at once.
	Credentials func(context.Context) (Credentials, error)
	// TeamOrigin is the origin somebody set by hand. It counts only when
	// Cloudflare doesn't tell, because a token may be allowed to read the
	// applications and not the organization.
	TeamOrigin string
	// BaseURL is empty except in tests.
	BaseURL string
}

type cloudflare struct{ o CloudflareOptions }

// NewCloudflare reads the account through the Cloudflare API and keeps the
// applications in it.
func NewCloudflare(o CloudflareOptions) Keeper {
	if o.BaseURL == "" {
		o.BaseURL = cloudflareAPI
	}
	return cloudflare{o}
}

type wireRule map[string]json.RawMessage

func (w wireRule) rule() Rule {
	for kind, body := range w {
		return Rule{Kind: kind, Value: ruleValue(kind, body)}
	}
	return Rule{}
}

type wirePolicy struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Decision   string     `json:"decision"`
	Precedence int        `json:"precedence"`
	Include    []wireRule `json:"include"`
	Require    []wireRule `json:"require"`
	Exclude    []wireRule `json:"exclude"`
}

func (w wirePolicy) policy() Policy {
	rules := func(from []wireRule) (out []Rule) {
		for _, r := range from {
			out = append(out, r.rule())
		}
		return out
	}
	return Policy{Name: w.Name, Decision: w.Decision, Include: rules(w.Include), Require: rules(w.Require), Exclude: rules(w.Exclude)}
}

// skipsIdentity says that Access tries a policy before those about people.
func skipsIdentity(decision string) bool { return decision == "bypass" || decision == "non_identity" }

// inOrder puts policies in the order Access applies them.
func inOrder(policies []wirePolicy) []wirePolicy {
	out := slices.Clone(policies)
	slices.SortStableFunc(out, func(a, b wirePolicy) int {
		if x, y := skipsIdentity(a.Decision), skipsIdentity(b.Decision); x != y {
			if x {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Precedence, b.Precedence)
	})
	return out
}

type wireApplication struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Type              string   `json:"type"`
	Domain            string   `json:"domain"`
	SelfHostedDomains []string `json:"self_hosted_domains"`
	Destinations      []struct {
		Type      string `json:"type"`
		URI       string `json:"uri"`
		Overrides []struct {
			Behavior    string `json:"behavior"`
			PathPattern string `json:"path_pattern"`
		} `json:"overrides"`
	} `json:"destinations"`
	// Policies is nil when the answer doesn't carry the field at all, which is
	// not the same as an application without policies.
	Policies *[]wirePolicy `json:"policies"`
}

// application gathers every address an application applies to. Cloudflare
// ignores self_hosted_domains as soon as there are destinations; domain is the
// main one of them and is always kept.
func (w wireApplication) application() Application {
	app := Application{ID: w.ID, Name: w.Name, Type: w.Type}
	app.addAddress(w.Domain)
	for _, d := range w.Destinations {
		if d.Type != "" && d.Type != "public" {
			continue
		}
		app.addAddress(d.URI)
		for _, o := range d.Overrides {
			if o.Behavior == "public" {
				app.Overrides = append(app.Overrides, Override{Address: d.URI, Path: o.PathPattern})
			}
		}
	}
	if len(w.Destinations) == 0 {
		for _, d := range w.SelfHostedDomains {
			app.addAddress(d)
		}
	}
	if w.Policies != nil {
		app.PoliciesRead = true
		for _, p := range inOrder(*w.Policies) {
			app.Policies = append(app.Policies, p.policy())
		}
	}
	return app
}

func (app *Application) addAddress(address string) {
	address = strings.TrimSpace(address)
	if address != "" && !slices.Contains(app.Addresses, address) {
		app.Addresses = append(app.Addresses, address)
	}
}

func parseApplication(raw json.RawMessage) (Application, error) {
	var w wireApplication
	if err := json.Unmarshal(raw, &w); err != nil {
		return Application{}, err
	}
	app := w.application()
	app.Raw = slices.Clone(raw)
	return app, nil
}

// Applications lists every Access application of an account.
func Applications(ctx context.Context, o CloudflareOptions) ([]Application, error) {
	c := NewCloudflare(o).(cloudflare)
	cred, err := c.credentials(ctx)
	if err != nil {
		return nil, err
	}
	return c.applications(ctx, cred)
}

func (c cloudflare) applications(ctx context.Context, cred Credentials) ([]Application, error) {
	raw, err := c.list(ctx, cred, "access/apps")
	if err != nil {
		return nil, fmt.Errorf("read the Access applications: %w", err)
	}
	out := make([]Application, 0, len(raw))
	for _, item := range raw {
		app, err := parseApplication(item)
		if err != nil {
			return nil, fmt.Errorf("read the Access applications: %w", err)
		}
		out = append(out, app)
	}
	return out, nil
}

// An unreadable policy affects only addresses covered by that application.
func (c cloudflare) withPolicies(ctx context.Context, app Application) Application {
	if app.PoliciesRead || !judgedByPolicies(app.Type) {
		return app
	}
	if single, err := c.Application(ctx, app.ID); err == nil && single.PoliciesRead {
		return single
	}
	return app
}

func usesGroup(app Application) bool {
	for _, p := range app.Policies {
		for _, rules := range [][]Rule{p.Include, p.Require, p.Exclude} {
			if slices.ContainsFunc(rules, func(r Rule) bool { return r.Kind == "group" }) {
				return true
			}
		}
	}
	return false
}

func (c cloudflare) Account(ctx context.Context) (Account, error) {
	cred, err := c.credentials(ctx)
	if err != nil {
		return Account{}, err
	}
	all, err := c.applications(ctx, cred)
	if err != nil {
		return Account{}, err
	}
	var account Account
	for _, app := range all {
		account.Applications = append(account.Applications, c.withPolicies(ctx, app))
	}
	usesGroups := slices.ContainsFunc(account.Applications, usesGroup)
	if !usesGroups {
		return account, nil
	}
	groups, err := c.list(ctx, cred, "access/groups")
	if err != nil {
		const unread = "Who may come in after signing in can't be read"
		if errors.Is(err, errForbidden) {
			account.Remark = unread + ", because Cloudflare's key may not read groups. The permission for it is \"Access: Organizations, Identity Providers, and Groups\", Read."
		} else {
			account.Remark = fmt.Sprintf("%s: %v.", unread, err)
		}
		return account, nil
	}
	account.Groups = map[string]Policy{}
	for _, item := range groups {
		var w wirePolicy
		if json.Unmarshal(item, &w) == nil && w.ID != "" {
			account.Groups[w.ID] = w.policy()
		}
	}
	return account, nil
}

func (c cloudflare) TeamOrigin(ctx context.Context) (string, error) {
	byHand := NormalizeTeamOrigin(c.o.TeamOrigin)
	cred, err := c.credentials(ctx)
	if err == nil {
		var org struct {
			AuthDomain string `json:"auth_domain"`
		}
		if err = c.get(ctx, cred, "access/organizations", &org); err == nil {
			if origin := NormalizeTeamOrigin(org.AuthDomain); origin != "" {
				return origin, nil
			}
			err = errors.New("Cloudflare names no sign-in domain for this account")
		}
	}
	if byHand != "" {
		return byHand, nil
	}
	return "", err
}

func (c cloudflare) credentials(ctx context.Context) (Credentials, error) {
	cred, err := c.o.Credentials(ctx)
	if err != nil {
		return Credentials{}, err
	}
	if strings.TrimSpace(cred.Token) == "" || strings.TrimSpace(cred.AccountID) == "" {
		return Credentials{}, ErrNoCredentials
	}
	return cred, nil
}

type envelope struct {
	Success    bool            `json:"success"`
	Result     json.RawMessage `json:"result"`
	ResultInfo struct {
		TotalCount int `json:"total_count"`
	} `json:"result_info"`
}

// list reads every page. An application on a page nobody read could be the one
// that opens a door, so an incomplete listing is an error and not a shorter
// answer.
func (c cloudflare) list(ctx context.Context, cred Credentials, path string) ([]json.RawMessage, error) {
	var all []json.RawMessage
	seen := map[string]bool{}
	total := 0
	for page := 1; page <= maxPages; page++ {
		env, err := c.fetch(ctx, cred, fmt.Sprintf("%s?per_page=%d&page=%d", path, pageSize, page))
		if err != nil {
			return nil, err
		}
		items, err := uniquePage(env.Result, seen)
		if err != nil {
			return nil, err
		}
		fresh := len(items)
		all = append(all, items...)
		total = max(total, env.ResultInfo.TotalCount)
		if len(all) >= total && (total > 0 || fresh == 0) {
			return all, nil
		}
		if fresh == 0 {
			return nil, fmt.Errorf("Cloudflare lists %d entries and gave only %d", total, len(all))
		}
	}
	return nil, fmt.Errorf("Cloudflare's list didn't end after %d pages", maxPages)
}

// A provider can repeat an ID across page boundaries. Entries without an
// ID must still reach the decoder so their validity is judged there.
func uniquePage(raw json.RawMessage, seen map[string]bool) ([]json.RawMessage, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("Cloudflare's answer can't be read: %w", err)
	}
	var all []json.RawMessage
	for _, item := range items {
		var id struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(item, &id); err != nil {
			return nil, fmt.Errorf("Cloudflare's answer can't be read: %w", err)
		}
		if id.ID != "" && seen[id.ID] {
			continue
		}
		seen[id.ID] = true

		all = append(all, item)
	}
	return all, nil
}

func (c cloudflare) get(ctx context.Context, cred Credentials, path string, into any) error {
	env, err := c.fetch(ctx, cred, path)
	if err != nil {
		return err
	}
	return json.Unmarshal(env.Result, into)
}

func (c cloudflare) fetch(ctx context.Context, cred Credentials, path string) (envelope, error) {
	return c.send(ctx, cred, http.MethodGet, path, nil)
}

func (c cloudflare) send(ctx context.Context, cred Credentials, method, path string, content []byte) (envelope, error) {
	var env envelope
	where := fmt.Sprintf("%s/accounts/%s/%s", strings.TrimRight(c.o.BaseURL, "/"), url.PathEscape(cred.AccountID), path)
	req, err := http.NewRequestWithContext(ctx, method, where, bytes.NewReader(content))
	if err != nil {
		return env, err
	}
	if len(content) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+cred.Token)
	resp, err := c.o.Doer.Do(req)
	if err != nil {
		return env, fmt.Errorf("Cloudflare doesn't answer: %w", withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	return decodeEnvelope(resp)
}

func decodeEnvelope(resp *http.Response) (envelope, error) {
	var env envelope
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return env, fmt.Errorf("Cloudflare's answer broke off: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return env, errNotThere
	}
	if resp.StatusCode == http.StatusForbidden {
		return env, errForbidden
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return env, fmt.Errorf("Cloudflare refused (HTTP %d)", resp.StatusCode)
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return env, fmt.Errorf("Cloudflare's answer can't be read: %w", err)
	}
	if !env.Success {
		return env, errors.New("Cloudflare refused")
	}
	return env, nil
}

// withoutURL drops the address from a transport error: it holds the account ID.
func withoutURL(err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		return wrapped.Err
	}
	return err
}

// NormalizeTeamOrigin turns what Cloudflare or a person writes for the team's
// sign-in into its origin, and anything that isn't one into "".
func NormalizeTeamOrigin(raw string) string {
	value := strings.TrimSpace(strings.TrimRight(raw, "/"))
	if value == "" {
		return ""
	}
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
		return ""
	}
	return "https://" + strings.ToLower(parsed.Host)
}
