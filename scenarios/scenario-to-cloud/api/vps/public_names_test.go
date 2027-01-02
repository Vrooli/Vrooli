package vps

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"scenario-to-cloud/apphealth"
	"scenario-to-cloud/apphealth/apphealthtest"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/execplan"
)

// releaseTo deploys a website whose public names behave as sites says.
func releaseTo(t *testing.T, web *apphealthtest.Web) (Trace, *ExecutionError) {
	t.Helper()
	h := newHarness(t, newFakeTarget(), loadFixtures(t).Workloads["stateless-web"], "public-names")
	asker := web.Asker()
	h.website = &asker
	return h.execute(context.Background(), h.compile(execplan.ScopeFull, execplan.Observations{}), Identity{OperationID: "op-1", Fence: 1})
}

func siteName(t *testing.T) string {
	t.Helper()
	return fixtureManifest(loadFixtures(t).Workloads["stateless-web"]).Edge.Domain
}

func readinessDetail(trace Trace) string {
	for _, a := range trace.Actions {
		if strings.HasPrefix(a.ID, "verify.readiness") {
			return a.Detail
		}
	}
	return ""
}

// A release counts only when visitors get it. Each of these used to look like
// a success, or like a plain error, from its status code alone.
func TestAReleaseThatVisitorsDoNotGetIsNotASuccess(t *testing.T) {
	name := siteName(t)
	app := fixtureManifest(loadFixtures(t).Workloads["stateless-web"]).Scenario.ID
	good := apphealthtest.App(app+"-ui", runningBuild, "start-1")
	const other = "198.51.100.7"
	for fault, tc := range map[string]struct {
		site    http.Handler
		pointAt string
		verdict apphealth.Verdict
	}{
		"the name is missing in the web server's file": {nil, targetAddress, apphealth.WebServerOnly},
		"the old release still answers":                {apphealthtest.App(app+"-ui", "sha256:old", "start-0"), targetAddress, apphealth.OtherRelease},
		"the app is down behind the web server":        {apphealthtest.Says(http.StatusBadGateway, ""), targetAddress, apphealth.AppDown},
		"the name points at another server":            {good, other, apphealth.OtherServer},
	} {
		t.Run(fault, func(t *testing.T) {
			web := apphealthtest.New(t)
			web.Computer(targetAddress, apphealthtest.Sites{name: tc.site})
			web.Computer(other, apphealthtest.Sites{name: apphealthtest.App(app+"-ui", runningBuild, "start-other")})
			web.Point(name, tc.pointAt)
			_, execErr := releaseTo(t, web)
			if execErr == nil || !strings.HasPrefix(execErr.ActionID, "verify.readiness") {
				t.Fatalf("release = %v, want the readiness step to fail", execErr)
			}
			if !strings.Contains(execErr.Error(), name) {
				t.Errorf("error = %q, want the name in it", execErr)
			}
			if !strings.Contains(execErr.Error(), wordsOf(tc.verdict)) {
				t.Errorf("error = %q, want %q", execErr, wordsOf(tc.verdict))
			}
		})
	}
}

func wordsOf(v apphealth.Verdict) string {
	return map[apphealth.Verdict]string{
		apphealth.WebServerOnly: "answered by the web server, not by the app",
		apphealth.OtherRelease:  "another release answers",
		apphealth.AppDown:       "the app doesn't answer",
		apphealth.OtherServer:   "another computer answers",
	}[v]
}

func TestAReleaseWithoutAKnownReleaseSaysSo(t *testing.T) {
	name := siteName(t)
	app := fixtureManifest(loadFixtures(t).Workloads["stateless-web"]).Scenario.ID
	web := apphealthtest.New(t)
	web.Computer(targetAddress, apphealthtest.Sites{name: apphealthtest.App(app, "", "")})
	web.Point(name, targetAddress)
	trace, execErr := releaseTo(t, web)
	if execErr != nil {
		t.Fatalf("release: %v", execErr)
	}
	if detail := readinessDetail(trace); !strings.Contains(detail, "answers, release not known") {
		t.Errorf("detail = %q", detail)
	}
}

func TestAReleaseBehindASignInReliesOnTheTarget(t *testing.T) {
	name := siteName(t)
	app := fixtureManifest(loadFixtures(t).Workloads["stateless-web"]).Scenario.ID
	const front = "198.51.100.7"
	web := apphealthtest.New(t)
	web.Computer(targetAddress, apphealthtest.Sites{name: apphealthtest.App(app, runningBuild, "start-1")})
	web.Computer(front, apphealthtest.Sites{name: http.RedirectHandler("https://team.cloudflareaccess.com/", http.StatusFound)})
	web.Point(name, front)
	trace, execErr := releaseTo(t, web)
	if execErr != nil {
		t.Fatalf("release: %v", execErr)
	}
	if detail := readinessDetail(trace); !strings.Contains(detail, "behind a sign-in, can't be checked from outside") {
		t.Errorf("detail = %q", detail)
	}
}

func TestEveryServedNameIsAsked(t *testing.T) {
	spec := domain.EdgeSpec{
		ScenarioID: "shop", Domain: "shop.example", RedirectHosts: []string{"www.shop.example"},
		Routes: []domain.EdgeRoute{{Host: "Shop.example", ListenerID: "shop/ui"}, {Host: "shop.example", ListenerID: "shop/api"}, {Host: "mail.shop.example", ListenerID: "mailer/ui"}},
	}
	asked := 0
	got := PublicQuestions(spec, targetAddress, "/api/v1/health", func(app string) string { asked++; return "build-of-" + app })
	want := []apphealth.Question{
		{Name: "shop.example", Path: "/api/v1/health", App: "shop", Build: "build-of-shop", Target: targetAddress},
		{Name: "mail.shop.example", Path: domain.DefaultHealthPath, App: "mailer", Build: "build-of-mailer", Target: targetAddress},
		{Name: "www.shop.example", Path: "/api/v1/health", App: "shop", LeadsTo: "shop.example", Target: targetAddress},
	}
	if len(got) != len(want) || asked != 2 {
		t.Fatalf("questions = %+v, asked the target %d times", got, asked)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("question %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
