package access

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
)

// Keeper reads the account and changes applications in it. It can remove one
// and put a saved one back, and nothing else: it has no way to write a policy
// that nobody had written before.
type Keeper interface {
	Setup
	// Application reads one application as it is now.
	Application(ctx context.Context, id string) (Application, error)
	// Remove removes one. That it is gone already is no error.
	Remove(ctx context.Context, id string) error
	// PutBack writes a saved application, over the one with the ID instead
	// when that isn't empty, and returns what Cloudflare has afterwards. Only
	// writing over one keeps its audience tag, by which the apps recognize a
	// sign-in.
	PutBack(ctx context.Context, saved Application, instead string) (Application, error)
}

func (c cloudflare) Application(ctx context.Context, id string) (Application, error) {
	cred, err := c.credentials(ctx)
	if err != nil {
		return Application{}, err
	}
	env, err := c.fetch(ctx, cred, "access/apps/"+url.PathEscape(id))
	if err != nil {
		return Application{}, err
	}
	return parseApplication(env.Result)
}

func (c cloudflare) Remove(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("an application without an ID can't be removed")
	}
	cred, err := c.credentials(ctx)
	if err != nil {
		return err
	}
	_, err = c.send(ctx, cred, http.MethodDelete, "access/apps/"+url.PathEscape(id), nil)
	if errors.Is(err, errNotThere) {
		return nil
	}
	return err
}

func (c cloudflare) PutBack(ctx context.Context, saved Application, instead string) (Application, error) {
	cred, err := c.credentials(ctx)
	if err != nil {
		return Application{}, err
	}
	content, err := c.forWriting(ctx, cred, saved.Raw)
	if err != nil {
		return Application{}, err
	}
	method, path := http.MethodPost, "access/apps"
	if instead != "" {
		method, path = http.MethodPut, "access/apps/"+url.PathEscape(instead)
	}
	env, err := c.send(ctx, cred, method, path, content)
	if err != nil {
		return Application{}, err
	}
	written, err := parseApplication(env.Result)
	if err != nil {
		return Application{}, fmt.Errorf("Cloudflare's answer can't be read: %w", err)
	}
	// What counts is what Cloudflare has, not what it said it took.
	now, err := c.Application(ctx, written.ID)
	if err != nil {
		return Application{}, fmt.Errorf("read the application back: %w", err)
	}
	if !sameRules(now, saved) {
		return now, errors.New("Cloudflare has something else than what was saved")
	}
	return now, nil
}

// forWriting turns what Cloudflare gave into what it accepts: without the
// fields it sets itself.
func (c cloudflare) forWriting(ctx context.Context, cred Credentials, raw json.RawMessage) ([]byte, error) {
	var app map[string]json.RawMessage
	if err := json.Unmarshal(raw, &app); err != nil {
		return nil, fmt.Errorf("the saved application can't be read: %w", err)
	}
	for _, own := range []string{"id", "uid", "aud", "created_at", "updated_at"} {
		delete(app, own)
	}
	var destinations []json.RawMessage
	if json.Unmarshal(app["destinations"], &destinations) == nil && len(destinations) > 0 {
		delete(app, "self_hosted_domains")
	}
	var policies []map[string]json.RawMessage
	if err := json.Unmarshal(app["policies"], &policies); err != nil {
		return nil, fmt.Errorf("the saved application has no readable policies: %w", err)
	}
	preparePolicies(policies, c.linksHold(ctx, cred, policies))
	rewritten, err := json.Marshal(policies)
	if err != nil {
		return nil, err
	}
	app["policies"] = rewritten
	return json.Marshal(app)
}

// Use references for every policy or inline all their saved rules. A
// mixed representation is not accepted by Cloudflare.
func preparePolicies(policies []map[string]json.RawMessage, linked bool) {
	for i, p := range policies {
		if !linked {
			for _, own := range []string{"id", "uid", "reusable", "app_count", "created_at", "updated_at"} {
				delete(p, own)
			}
			continue
		}
		link := map[string]json.RawMessage{"id": p["id"]}
		if p["precedence"] != nil {
			link["precedence"] = p["precedence"]
		}
		policies[i] = link
	}
}

// linksHold says whether all the policies are shared ones that still say what
// they said. Then the application points to them again; otherwise it gets the
// saved wording as its own, because a shared policy may have been loosened
// since. Cloudflare doesn't take a mixture.
func (c cloudflare) linksHold(ctx context.Context, cred Credentials, policies []map[string]json.RawMessage) bool {
	if len(policies) == 0 {
		return false
	}
	for _, p := range policies {
		var id string
		if string(p["reusable"]) != "true" || json.Unmarshal(p["id"], &id) != nil || id == "" {
			return false
		}
		var now map[string]json.RawMessage
		if c.get(ctx, cred, "access/policies/"+url.PathEscape(id), &now) != nil {
			return false
		}
		for _, field := range []string{"decision", "include", "require", "exclude", "session_duration", "approval_required", "isolation_required", "purpose_justification_required"} {
			if !sameJSON(p[field], now[field]) {
				return false
			}
		}
	}
	return true
}

// sameRules says whether two applications hold the same doors in the same way.
func sameRules(a, b Application) bool {
	addresses := func(app Application) []string { out := slices.Clone(app.Addresses); slices.Sort(out); return out }
	return a.PoliciesRead && b.PoliciesRead && a.Type == b.Type &&
		slices.Equal(addresses(a), addresses(b)) && slices.Equal(a.Overrides, b.Overrides) &&
		slices.EqualFunc(a.Policies, b.Policies, samePolicy)
}

func samePolicy(a, b Policy) bool {
	return a.Decision == b.Decision && slices.Equal(a.Include, b.Include) &&
		slices.Equal(a.Require, b.Require) && slices.Equal(a.Exclude, b.Exclude)
}

// sameContent compares two applications as Cloudflare gave them, leaving out
// when they were written.
func sameContent(a, b json.RawMessage) bool {
	var x, y map[string]any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(withoutTimes(x), withoutTimes(y))
}

func withoutTimes(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for _, own := range []string{"created_at", "updated_at", "app_count"} {
			delete(t, own)
		}
		for k, inner := range t {
			t[k] = withoutTimes(inner)
		}
	case []any:
		for i, inner := range t {
			t[i] = withoutTimes(inner)
		}
	}
	return v
}

// sameJSON treats an absent field like an empty one.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	return reflect.DeepEqual(emptied(x), emptied(y))
}

func emptied(v any) any {
	switch t := v.(type) {
	case []any:
		if len(t) == 0 {
			return nil
		}
	case string:
		if t == "" {
			return nil
		}
	case bool:
		if !t {
			return nil
		}
	}
	return v
}
