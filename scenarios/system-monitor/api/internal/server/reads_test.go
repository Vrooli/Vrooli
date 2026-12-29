package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// everyCall finds what this app serves, with its method: the routes in its
// source and the procedures in its contracts.
func everyCall(t *testing.T) []string {
	t.Helper()
	var found []string
	route := regexp.MustCompile(`"((?:GET|POST|PUT|PATCH|DELETE) /[^"]+)"`)
	for _, pattern := range []string{"*.go", "../handlers/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range route.FindAllStringSubmatch(string(source), -1) {
				found = append(found, match[1])
			}
		}
	}
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		if !strings.HasPrefix(string(file.Package()), "vrooli.system_monitor.v1") {
			return true
		}
		for i := range file.Services().Len() {
			service := file.Services().Get(i)
			for j := range service.Methods().Len() {
				found = append(found, "POST /"+string(service.FullName())+"/"+string(service.Methods().Get(j).Name()))
			}
		}
		return true
	})
	return found
}

// everyRead is the part of it that may be for looking.
func everyRead(t *testing.T) []string {
	t.Helper()
	var found []string
	for _, call := range everyCall(t) {
		method, path, _ := strings.Cut(call, " ")
		if method == http.MethodGet || strings.HasPrefix(path, "/vrooli.") {
			found = append(found, path)
		}
	}
	return found
}

func look(path string) *http.Request {
	method := http.MethodGet
	if strings.HasPrefix(path, "/vrooli.") {
		method = http.MethodPost
	}
	r := httptest.NewRequest(method, strings.ReplaceAll(path, "{id}", "one"), nil)
	r.RemoteAddr, r.Host = "127.0.0.1:43121", "127.0.0.1:16914"
	return r
}

// A new read shows nothing to the network until somebody decides that it may.
func TestEveryReadIsAReadingOrNeedsASignIn(t *testing.T) {
	owner := authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Roles: []string{"owner"}, AuthenticationMethods: []string{"pwd"}}).cfg
	open := &apiAuthPolicy{signIn: owner}
	walked := map[string]bool{}
	readings := 0
	for _, path := range everyRead(t) {
		route := classifyAPIAuthRoute(look(path))
		if route.public || route.effect != authEffectRead {
			continue
		}
		walked[path] = true
		kind, listed := reads[path]
		planning := strings.HasPrefix(path, "/"+tasksconnect.TaskServiceName+"/")
		if !listed && !planning {
			t.Errorf("%s is not in the table", path)
		}
		if code, _ := answer(open, look(path)); code != http.StatusOK {
			t.Errorf("%s at this computer: %d", path, code)
		}
		near := look(path)
		fromPage("192.168.1.9", "192.168.1.2:24965")(near)
		if code, _ := answer(open, near); (code == http.StatusOK) == planning {
			t.Errorf("%s from a phone at home: %d", path, code)
		}
		far := look(path)
		outside(far)
		rec := httptest.NewRecorder()
		open.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })).ServeHTTP(rec, far)
		if kind == reading {
			readings++
			if rec.Code != http.StatusOK {
				t.Errorf("the reading %s from elsewhere: %d", path, rec.Code)
			}
			continue
		}
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("X-Vrooli-Sign-In") != "owner" {
			t.Errorf("%s from elsewhere: %d, sign-in %q", path, rec.Code, rec.Header().Get("X-Vrooli-Sign-In"))
		}
		far = look(path)
		outside(far)
		far.Header.Set("Authorization", "Bearer fixture-token")
		if code, _ := answer(open, far); code != http.StatusOK {
			t.Errorf("%s for the owner elsewhere: %d", path, code)
		}
	}
	for path := range reads {
		if !walked[path] {
			t.Errorf("%s is in the table and nobody serves it", path)
		}
	}
	if len(walked) < 60 || readings < 8 {
		t.Errorf("walked only %d reads, %d of them readings", len(walked), readings)
	}
	// The table must not call these a reading by mistake.
	for _, path := range []string{"Logs", "/logs", "orensics", "eports", "ettings", "/debug/", "rocess", "/disk/details", "GetDiskDetail", "achines", "lert", "nvestigation", "cript", "apacity"} {
		for listed, kind := range reads {
			if kind == reading && strings.Contains(listed, path) {
				t.Errorf("%s shows more than a figure", listed)
			}
		}
	}
	unknown := look("/api/v1/something/new")
	outside(unknown)
	if code, _ := answer(open, unknown); code != http.StatusUnauthorized {
		t.Errorf("an unknown read from elsewhere: %d", code)
	}
}

// The page asks for a sign-in only where it helps.
func TestOnlyWhatASignInLiftsAsksForIt(t *testing.T) {
	desktop := authn.Config{Providers: []authn.Provider{stubAuthProvider{source: identity.SourcePersonalLocal}}}
	guest := authPolicyForPrincipal(identity.Principal{Kind: identity.ActorHuman, Subject: "guest"}).cfg
	dir, _ := office(t, "")
	for name, c := range map[string]struct {
		policy *apiAuthPolicy
		r      *http.Request
		want   int
		header string
	}{
		"a phone":                 {&apiAuthPolicy{signIn: guest}, at(taskService+"PlanTask", outside), 401, "owner"},
		"a phone changes a thing": {&apiAuthPolicy{signIn: guest}, at("/vrooli.system_monitor.v1.settings.SettingsService/UpdateSettings", outside), 401, "owner"},
		"the packaged app":        {&apiAuthPolicy{cfg: desktop, signIn: desktop}, at("/api/v1/logs", nil), 401, ""},
		"signed in, not allowed":  {&apiAuthPolicy{signIn: guest}, at(taskService+"PlanTask", both(outside, header("Authorization", "Bearer fixture-token"))), 403, ""},
		"an unproven agent":       {&apiAuthPolicy{signIn: guest}, at(taskService+"PlanTask", header("X-Agent-Identity-Token", "forged")), 401, ""},
		"another computer":        {&apiAuthPolicy{signIn: guest, callers: newCarriedCallers(dir)}, unproven(taskService+"PlanTask", ""), 401, ""},
	} {
		rec := httptest.NewRecorder()
		c.policy.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })).ServeHTTP(rec, c.r)
		if rec.Code != c.want || rec.Header().Get("X-Vrooli-Sign-In") != c.header {
			t.Errorf("%s: %d %q, want %d %q", name, rec.Code, rec.Header().Get("X-Vrooli-Sign-In"), c.want, c.header)
		}
	}
}
