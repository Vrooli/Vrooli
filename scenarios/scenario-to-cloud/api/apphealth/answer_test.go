package apphealth_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"scenario-to-cloud/apphealth"
	at "scenario-to-cloud/apphealth/apphealthtest"
)

const (
	target    = "203.0.113.10"
	elsewhere = "198.51.100.7"
	newBuild  = "sha256:aaaaaaaaaaaaaaaa"
	oldBuild  = "sha256:bbbbbbbbbbbbbbbb"
)

func TestWhoAnswersUnderAName(t *testing.T) {
	unwell := at.Says(503, `{"service":"shop-ui","build_identity":"`+newBuild+`","status":"unhealthy"}`)
	for name, tc := range map[string]struct {
		site   http.Handler
		build  string
		want   apphealth.Verdict
		broken bool
	}{
		"the page server in the right release":         {at.App("shop-ui", newBuild, "s1"), newBuild, apphealth.Served, false},
		"the API in the right release":                 {at.App("shop-api", newBuild, "s1"), newBuild, apphealth.Served, false},
		"a display name with the right build":          {at.App("The Shop", newBuild, "s1"), newBuild, apphealth.Served, false},
		"the old release still answers":                {at.App("shop-ui", oldBuild, "s1"), newBuild, apphealth.OtherRelease, true},
		"another app":                                  {at.App("blog-ui", oldBuild, "s1"), newBuild, apphealth.OtherApp, true},
		"another app without a build":                  {at.App("blog", "", ""), newBuild, apphealth.OtherApp, true},
		"the app doesn't say its release":              {at.App("shop", "", ""), newBuild, apphealth.ReleaseUnknown, false},
		"the target doesn't say its release":           {at.App("shop", newBuild, "s1"), "", apphealth.ReleaseUnknown, false},
		"the name is missing in the web server's file": {nil, newBuild, apphealth.WebServerOnly, true},
		"a page instead of a health answer":            {at.Says(200, "<html>Welcome</html>"), newBuild, apphealth.WebServerOnly, true},
		"JSON that names no app":                       {at.Says(200, `{"status":"ok"}`), newBuild, apphealth.WebServerOnly, true},
		"an empty 204":                                 {at.Says(204, ""), newBuild, apphealth.WebServerOnly, true},
		"the app is down behind the web server":        {at.Says(502, ""), newBuild, apphealth.AppDown, true},
		"the app says it isn't well":                   {unwell, newBuild, apphealth.AppUnhealthy, true},
		"the name sends visitors to another":           {at.LeadsTo("other.example"), newBuild, apphealth.LeadsElsewhere, true},
	} {
		t.Run(name, func(t *testing.T) {
			web := at.New(t)
			web.Computer(target, at.Sites{"shop.example": tc.site})
			web.Point("shop.example", target)
			a := web.Asker().Ask(context.Background(), apphealth.Question{Name: "shop.example", Path: "/health", App: "shop", Build: tc.build})
			if a.Verdict != tc.want || a.Broken() != tc.broken || a.Detail == "" {
				t.Fatalf("answer = %+v, want %s (broken %v)", a, tc.want, tc.broken)
			}
			if proven := (apphealth.Answers{a}).Proven(); proven != (tc.want == apphealth.Served) {
				t.Errorf("proven = %v for %s", proven, a.Verdict)
			}
		})
	}
}

func TestAnAliasMustLeadToTheWebsite(t *testing.T) {
	web := at.New(t)
	web.Computer(target, at.Sites{"www.good.example": at.LeadsTo("good.example"), "www.bad.example": at.LeadsTo("parked.example")})
	for _, name := range []string{"www.good.example", "www.bad.example", "www.gone.example"} {
		web.Point(name, target)
	}
	for name, want := range map[string]apphealth.Verdict{
		"good.example": apphealth.Served, "bad.example": apphealth.LeadsElsewhere,
		"gone.example": apphealth.WebServerOnly, "none.example": apphealth.NotSetUp,
	} {
		a := web.Asker().Ask(context.Background(), apphealth.Question{Name: "www." + name, Path: "/health", App: "shop", LeadsTo: name})
		if a.Verdict != want {
			t.Errorf("www.%s = %+v, want %s", name, a, want)
		}
	}
}

func TestTheSameReleaseOnAnotherComputerIsFound(t *testing.T) {
	web := at.New(t)
	web.Computer(target, at.Sites{"*": at.App("shop-ui", newBuild, "here")})
	web.Computer(elsewhere, at.Sites{"*": at.App("shop-ui", newBuild, "there")})
	direct := apphealth.Question{Name: "shop.example", Path: "/health", App: "shop", Build: newBuild, Address: target}
	outside := direct
	outside.Address = ""
	for address, want := range map[string]apphealth.Verdict{target: apphealth.Served, elsewhere: apphealth.OtherServer} {
		web.Point("shop.example", address)
		k := web.Asker()
		got := k.SameServer(context.Background(), direct, k.Ask(context.Background(), direct), k.Ask(context.Background(), outside))
		if got.Verdict != want {
			t.Errorf("pointing at %s = %+v, want %s", address, got, want)
		}
	}
}

func TestARestartBetweenTwoAnswersIsNotAnotherComputer(t *testing.T) {
	web := at.New(t)
	web.Computer(target, at.Sites{"*": at.App("shop-ui", newBuild, "after")})
	web.Point("shop.example", target)
	q := apphealth.Question{Name: "shop.example", Path: "/health", App: "shop", Build: newBuild, Address: target}
	before := apphealth.Answer{Name: q.Name, Verdict: apphealth.Served, Start: "before"}
	now := web.Asker().Ask(context.Background(), q)
	if got := web.Asker().SameServer(context.Background(), q, before, now); got.Verdict != apphealth.Served {
		t.Fatalf("answer = %+v", got)
	}
}

func TestANameWithoutAnAnswerIsBroken(t *testing.T) {
	web := at.New(t)
	web.Point("off.example", elsewhere)
	for _, name := range []string{"off.example", "unknown.example"} {
		if a := web.Asker().Ask(context.Background(), apphealth.Question{Name: name, Path: "/health", App: "shop"}); a.Verdict != apphealth.NoAnswer {
			t.Errorf("%s = %+v", name, a)
		}
	}
}

// Running out of time while asking again must not hide what was seen.
func TestTheFirstReasonSurvivesTheDeadline(t *testing.T) {
	web := at.New(t)
	var asked atomic.Int32
	web.Computer(target, at.Sites{"*": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		<-r.Context().Done()
	})})
	web.Point("shop.example", target)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	k := web.Asker()
	k.Patience = time.Minute
	if a := k.Ask(ctx, apphealth.Question{Name: "shop.example", Path: "/health", App: "shop"}); a.Verdict != apphealth.AppDown {
		t.Fatalf("answer = %+v", a)
	}
}

// A website behind a sign-in can't be checked from outside. The target's own
// answer decides, so a bad release behind a sign-in is still found.
func TestANameBehindASignInIsAskedAtTheTarget(t *testing.T) {
	access := http.RedirectHandler("https://team.cloudflareaccess.com/cdn-cgi/access/login/shop.example", http.StatusFound)
	password := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", "Basic")
		w.WriteHeader(http.StatusUnauthorized)
	})
	good := at.App("shop-ui", newBuild, "s1")
	for name, tc := range map[string]struct {
		front, app http.Handler
		target     string
		want       apphealth.Verdict
		proven     bool
	}{
		"Cloudflare Access":              {access, good, target, apphealth.BehindSignIn, true},
		"a password":                     {password, good, target, apphealth.BehindSignIn, true},
		"the old release behind it":      {access, at.App("shop-ui", oldBuild, "s0"), target, apphealth.OtherRelease, false},
		"nothing behind it":              {access, nil, target, apphealth.WebServerOnly, false},
		"a sign-in at the target itself": {access, access, target, apphealth.LeadsElsewhere, false},
		"no target to ask":               {access, good, "", apphealth.ReleaseUnknown, false},
		"another website's sign-in page": {at.LeadsTo("cloudflareaccess.com.other.example"), good, target, apphealth.LeadsElsewhere, false},
	} {
		t.Run(name, func(t *testing.T) {
			web := at.New(t)
			web.Computer(elsewhere, at.Sites{"shop.example": tc.front})
			web.Computer(target, at.Sites{"shop.example": tc.app})
			web.Point("shop.example", elsewhere)
			a := web.Asker().Ask(context.Background(), apphealth.Question{Name: "shop.example", Path: "/health", App: "shop", Build: newBuild, Target: tc.target})
			if a.Verdict != tc.want || (apphealth.Answers{a}).Proven() != tc.proven {
				t.Fatalf("answer = %+v, want %s", a, tc.want)
			}
			if tc.proven && a.Report.Unavailable {
				t.Error("what the app says about itself at the target must be kept")
			}
		})
	}
}

func TestProofNeedsAnAnswer(t *testing.T) {
	if (apphealth.Answers{}).Proven() || (apphealth.Answers{{Verdict: apphealth.NotSetUp}}).Proven() {
		t.Fatal("no answer proves nothing")
	}
}
