package access

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"tunnel-manager/internal/httpc"
)

const loginPath = "/cdn-cgi/access/login"

// look asks for one path as a stranger and says what that means. team is the
// origin of our own sign-in, or "" when it isn't known.
//
// Open means that the stranger got the app's own answer, whatever that answer
// is: an app that refuses by itself was reached all the same. So the same
// request also goes to the app on this computer. Whatever can't be recognized
// that way could not be checked, and neither could an answer that Cloudflare
// made itself, even if the app would say the same.
func look(ctx context.Context, v *visit, local httpc.Doer, target, path, team string) Check {
	c := Check{Path: path}
	say := func(s State, format string, args ...any) Check {
		c.State, c.Detail = s, fmt.Sprintf(format, args...)
		return c
	}
	got, err := v.get(ctx, path)
	if err != nil {
		return say(NotKnown, "could not be checked: %v", err)
	}
	c.Status, c.Ray = got.status, got.ray

	if check, done := c.classifyEdge(got, v.host, team); done {
		return check
	}
	own, err := askLocally(ctx, local, target, v.host, path)
	if err != nil {
		if errors.Is(err, errNoWebAddress) {
			return say(NotKnown, "could not be checked: a stranger gets HTTP %d, and there is no web address here to compare it with", got.status)
		}
		return say(NotKnown, "could not be checked, because the app doesn't answer on this computer; it may be stopped (a stranger gets HTTP %d)", got.status)
	}
	c.LocalStatus = own.status
	c.SameAsLocal = sameAnswer(got, own)
	if !c.SameAsLocal {
		return say(NotKnown, "could not be checked: a stranger gets HTTP %d, which isn't the app's own answer (HTTP %d)", got.status, own.status)
	}
	if v.proof.Missing != "" {
		return say(NotKnown, "the app answered (HTTP %d), but this request doesn't count as a stranger's: %s", got.status, v.proof.Missing)
	}
	return say(Open, "a stranger gets the app's own answer (HTTP %d)", got.status)
}

// classifyEdge separates Cloudflare responses from replies that must be
// compared with the local app before they can count as evidence.
func (c Check) classifyEdge(got answer, host, team string) (Check, bool) {
	say := func(state State, format string, args ...any) (Check, bool) {
		c.State, c.Detail = state, fmt.Sprintf(format, args...)
		return c, true
	}
	if to := got.location; to != nil && to.Scheme == "https" && strings.HasPrefix(to.Path, loginPath) && !strings.EqualFold(to.Host, host) {
		switch {
		case team == "":
			return say(NotKnown, "leads to a Cloudflare sign-in, and it isn't known whether it is ours")
		case "https://"+strings.ToLower(to.Host) == team:
			return say(Asks, "leads to our sign-in")
		}
		return say(NotKnown, "leads to a sign-in that isn't ours, at %s", to.Host)
	}
	switch {
	case got.ray == "":
		return say(NotKnown, "could not be checked: the answer didn't come through Cloudflare")
	case !got.passedOn:
		return say(NotKnown, "could not be checked: Cloudflare answered in the app's place (HTTP %d)", got.status)
	case got.status == http.StatusTooManyRequests, got.status >= http.StatusInternalServerError:
		// An app that fails and a tunnel that can't reach it look alike.
		return say(NotKnown, "could not be checked: an error page (HTTP %d) says nothing about who gets in", got.status)
	}
	return c, false
}

var errNoWebAddress = errors.New("the route leads to no web address")

// askLocally makes the request the tunnel would make. It carries the marks of
// one that came from far away, because an app may answer this computer's own
// visitors differently.
func askLocally(ctx context.Context, local httpc.Doer, target, host, path string) (answer, error) {
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		return answer{}, errNoWebAddress
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(target, "/")+path, nil)
	if err != nil {
		return answer{}, err
	}
	const somebody = "203.0.113.1" // reserved for documentation
	req.Host = host
	req.Header.Set("Cf-Connecting-Ip", somebody)
	req.Header.Set("X-Forwarded-For", somebody)
	req.Header.Set("X-Forwarded-Proto", "https")
	return fetch(local, req)
}

// sameAnswer says whether two answers are the same one. They needn't be equal:
// pages carry times and one-time values, and Cloudflare adds a script to some.
func sameAnswer(outside, own answer) bool {
	if outside.status != own.status {
		return false
	}
	if own.location != nil || outside.location != nil {
		return own.location != nil && outside.location != nil && own.location.Path == outside.location.Path
	}
	if len(own.body) == 0 || len(outside.body) == 0 {
		// An empty refusal is what the tunnel itself gives for a name it
		// doesn't know, so it recognizes nobody.
		return len(own.body) == len(outside.body) && own.status < 400
	}
	if own.kind != outside.kind {
		return false
	}
	return similarBody(own.body, outside.body)
}

func similarBody(local, remote []byte) bool {
	if bytes.Equal(local, remote) {
		return true
	}
	wanted, have := words(local), words(remote)
	if len(wanted) == 0 {
		return false
	}
	found := 0
	for w := range wanted {
		if have[w] {
			found++
		}
	}
	return found*10 >= len(wanted)*8
}

// words are the words of a text without anything that holds a digit, which is
// where times, ports and one-time values are.
func words(text []byte) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(string(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if !strings.ContainsFunc(w, unicode.IsDigit) {
			out[w] = true
		}
	}
	return out
}

// samplePath turns a path pattern into a path it covers.
func samplePath(pattern string) string {
	path := strings.ReplaceAll(pattern, "*", "x")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}
