package apphealth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Verdict says who answered under a public name. A status code cannot say it:
// a web server answers 200 with nothing in it for a name it does not know.
type Verdict string

const (
	// Served is the app, in the release the target started.
	Served Verdict = "served"
	// ReleaseUnknown is the app, without proof of which release. It is neither
	// healthy nor broken.
	ReleaseUnknown Verdict = "release_not_known"
	// WebServerOnly is a success that does not come from the app.
	WebServerOnly Verdict = "answered_by_web_server"
	// AppDown is an error from something in front of the app.
	AppDown Verdict = "app_not_answering"
	// AppUnhealthy is the app itself, saying that it is not well.
	AppUnhealthy Verdict = "app_reports_unhealthy"
	OtherRelease Verdict = "other_release"
	OtherApp     Verdict = "other_app"
	// OtherServer is the right release on a computer other than the target.
	OtherServer    Verdict = "other_server"
	LeadsElsewhere Verdict = "leads_elsewhere"
	NoAnswer       Verdict = "no_answer"
	// BehindSignIn is a name that asks visitors to sign in first, so it can't be
	// checked from outside. The app was asked at the target instead, and gives
	// the right release there.
	BehindSignIn Verdict = "behind_sign_in"
	// NotSetUp is an alias without a DNS record. Nobody can reach it, and the
	// website works without it.
	NotSetUp Verdict = "name_not_set_up"
)

// Question is one public name and what should answer there.
type Question struct {
	Name string
	Path string
	// App is the scenario behind the name.
	App string
	// Build is the build the target says it runs, or empty.
	Build string
	// LeadsTo is set for an alias, which only sends visitors on.
	LeadsTo string
	// Address asks this computer directly, whatever DNS says.
	Address string
	// Target is the computer that should answer. It is asked directly when the
	// name is behind a sign-in.
	Target string
}

// Answer is what a visitor of that name gets.
type Answer struct {
	Name    string  `json:"name"`
	Verdict Verdict `json:"verdict"`
	Detail  string  `json:"detail"`
	// Report is what the app said about itself. It is Unavailable unless the
	// app answered.
	Report Report `json:"report"`
	// Start tells two running copies of one release apart.
	Start string `json:"-"`
}

// Broken says that visitors do not get the release that should be there.
func (a Answer) Broken() bool {
	switch a.Verdict {
	case Served, ReleaseUnknown, BehindSignIn, NotSetUp:
		return false
	}
	return true
}

func (a Answer) String() string { return a.Name + ": " + a.Detail }

// Answers holds one answer for each name.
type Answers []Answer

// Broken returns the first answer that is broken, or nil.
func (all Answers) Broken() *Answer {
	for i := range all {
		if all[i].Broken() {
			return &all[i]
		}
	}
	return nil
}

// Proven says that every name in use gives the right release, as far as it can
// be checked.
func (all Answers) Proven() bool {
	served := false
	for _, a := range all {
		if a.Broken() || a.Verdict == ReleaseUnknown {
			return false
		}
		served = served || a.Verdict != NotSetUp
	}
	return served
}

// Asker asks public names the way a visitor does. The zero value is ready.
type Asker struct {
	// Timeout bounds one request.
	Timeout time.Duration
	// Patience is how long a broken answer may still get better. A certificate
	// or a web server's reload can take a moment after a release.
	Patience time.Duration
	// Roots and Dial are for tests. Certificates are always checked.
	Roots *x509.CertPool
	Dial  func(ctx context.Context, network, address string) (net.Conn, error)
}

const (
	defaultAskTimeout = 10 * time.Second
	askAgainAfter     = 2 * time.Second
)

// AskAll asks every question at the same time and answers in their order.
func (k Asker) AskAll(ctx context.Context, questions []Question) Answers {
	out := make(Answers, len(questions))
	var wg sync.WaitGroup
	for i, q := range questions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = k.Ask(ctx, q)
		}()
	}
	wg.Wait()
	return out
}

// Ask asks one question, again while the answer is broken and Patience lasts.
func (k Asker) Ask(ctx context.Context, q Question) Answer {
	until := time.Now().Add(k.Patience)
	var before *Answer
	for {
		a := k.once(ctx, q)
		if before != nil && ctx.Err() != nil {
			// Out of time says nothing about the website; the last answer does.
			return *before
		}
		before = &a
		if !a.Broken() || time.Now().Add(askAgainAfter).After(until) {
			return a
		}
		select {
		case <-ctx.Done():
			return a
		case <-time.After(askAgainAfter):
		}
	}
}

// SameServer compares the answer under a name with the one the target itself
// gives. Two computers can run the same release, and only one of them is the
// target. A restart in between looks the same, so both are asked once more.
func (k Asker) SameServer(ctx context.Context, q Question, atTarget, public Answer) Answer {
	differ := func() bool {
		return !public.Broken() && !atTarget.Broken() && atTarget.Start != "" && public.Start != "" && atTarget.Start != public.Start
	}
	if differ() {
		outside := q
		outside.Address = ""
		public, atTarget = k.once(ctx, outside), k.once(ctx, q)
	}
	if differ() {
		public.Verdict, public.Detail = OtherServer, "another computer answers, not the one this release was put on"
	}
	return public
}

func (k Asker) client(q Question) (*http.Client, func()) {
	timeout := k.Timeout
	if timeout <= 0 {
		timeout = defaultAskTimeout
	}
	dial := k.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: timeout}).DialContext
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: k.Roots},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if q.Address != "" {
				_, port, err := net.SplitHostPort(address)
				if err != nil {
					return nil, err
				}
				address = net.JoinHostPort(q.Address, port)
			}
			return dial(ctx, network, address)
		},
	}
	if q.Address == "" {
		transport.Proxy = http.ProxyFromEnvironment
	}
	client := &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		// Another path of the same name is still that name. Any other target is
		// what this answer is about.
		if q.LeadsTo == "" && len(via) < 4 && next.URL.Scheme == "https" && strings.EqualFold(next.URL.Hostname(), q.Name) {
			return nil
		}
		return http.ErrUseLastResponse
	}}
	return client, transport.CloseIdleConnections
}

func (k Asker) once(ctx context.Context, q Question) Answer {
	a := k.look(ctx, q)
	if a.Verdict != BehindSignIn {
		return a
	}
	if q.Target == "" {
		a.Verdict = ReleaseUnknown
		return a
	}
	q.Address = q.Target
	atTarget := k.look(ctx, q)
	if atTarget.Verdict != Served {
		atTarget.Detail = a.Detail + ". At the target: " + atTarget.Detail
		return atTarget
	}
	a.Detail += ". At the target " + atTarget.Detail
	a.Report = atTarget.Report
	return a
}

// signIn says whether an answer comes from a sign-in in front of the website:
// Cloudflare Access, or a password asked for by a web server. Any other address
// a name leads to stays a fault, because nobody can tell it from a wrong one.
func signIn(resp *http.Response) bool {
	if resp.StatusCode == http.StatusUnauthorized {
		return resp.Header.Get("WWW-Authenticate") != ""
	}
	to, err := resp.Location()
	return err == nil && to.Scheme == "https" && strings.HasSuffix(strings.ToLower(to.Hostname()), ".cloudflareaccess.com")
}

func (k Asker) look(ctx context.Context, q Question) Answer {
	path := "/" + strings.TrimLeft(strings.TrimSpace(q.Path), "/")
	where := "https://" + q.Name + path
	now := time.Now()
	say := func(v Verdict, format string, args ...any) Answer {
		detail := fmt.Sprintf(format, args...)
		return Answer{Name: q.Name, Verdict: v, Detail: detail, Report: unavailable(where, detail, now)}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, where, nil)
	if err != nil {
		return say(NoAnswer, "this name cannot be asked: %v", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	client, done := k.client(q)
	defer done()
	resp, err := client.Do(req)
	if err != nil {
		var missing *net.DNSError
		if q.LeadsTo != "" && errors.As(err, &missing) && missing.IsNotFound {
			return say(NotSetUp, "it has no DNS record, so nobody can reach it")
		}
		var wrapped *url.Error
		if errors.As(err, &wrapped) {
			err = wrapped.Err
		}
		return say(NoAnswer, "nothing answers: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return say(NoAnswer, "the answer broke off: %v", err)
	}
	// The target has no sign-in of its own, so one that shows up there is a fault.
	if q.Address == "" && signIn(resp) {
		return say(BehindSignIn, "behind a sign-in, can't be checked from outside")
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		to, err := resp.Location()
		switch {
		case err != nil:
			return say(LeadsElsewhere, "it sends visitors on without saying where (%s)", resp.Status)
		case q.LeadsTo != "" && to.Scheme == "https" && strings.EqualFold(to.Hostname(), q.LeadsTo):
			return say(Served, "it leads to %s", q.LeadsTo)
		default:
			return say(LeadsElsewhere, "it sends visitors to %s://%s", to.Scheme, to.Host)
		}
	}
	return judge(q, resp, body, where, now, say)
}

// judge is the one rule for whether an answer comes from the app in the
// release that should run.
func judge(q Question, resp *http.Response, body []byte, where string, now time.Time, say func(Verdict, string, ...any) Answer) Answer {
	var from struct {
		Service string `json:"service"`
		Build   string `json:"build_identity"`
		Start   string `json:"start_operation_id"`
	}
	isJSON := json.Unmarshal(body, &from) == nil
	success := resp.StatusCode >= 200 && resp.StatusCode < 300
	if !isJSON || from.Service == "" && from.Build == "" {
		if !success {
			return say(AppDown, "the app doesn't answer, only something in front of it (%s)", resp.Status)
		}
		what := "the answer doesn't name the app"
		if len(strings.TrimSpace(string(body))) == 0 {
			what = "the answer is empty"
		}
		return say(WebServerOnly, "answered by the web server, not by the app: %s (%s)", what, resp.Status)
	}
	// The same build proves the app, whatever it calls itself.
	same := q.Build != "" && from.Build == q.Build
	switch {
	case same:
	case from.Service != "" && !names(from.Service, q.App):
		return say(OtherApp, "another app answers: %q, not %s", from.Service, q.App)
	case q.Build != "" && from.Build != "":
		return say(OtherRelease, "another release answers: build %s, not %s", short(from.Build), short(q.Build))
	}
	a := Answer{Name: q.Name, Report: Parse(where, body, now), Start: from.Start}
	switch {
	case !success:
		a.Verdict, a.Detail = AppUnhealthy, fmt.Sprintf("the app answers and says it isn't well (%s)", resp.Status)
		a.Report.Reason = a.Detail
	case same:
		a.Verdict, a.Detail = Served, "the app answers, in the release that was put there"
	case from.Build == "":
		a.Verdict, a.Detail = ReleaseUnknown, "answers, release not known: the app doesn't say which one it is"
	default:
		a.Verdict, a.Detail = ReleaseUnknown, "answers, release not known: the computer doesn't say which one it started"
	}
	return a
}

// names says whether a health answer's service is this app. Page servers and
// APIs add what they are.
func names(service, app string) bool {
	for _, own := range []string{app, app + "-ui", app + "-api"} {
		if app != "" && strings.EqualFold(service, own) {
			return true
		}
	}
	return false
}

func short(build string) string {
	kind, value, found := strings.Cut(build, ":")
	if !found {
		kind, value = "", build
	} else {
		kind += ":"
	}
	return kind + value[:min(len(value), 12)]
}
