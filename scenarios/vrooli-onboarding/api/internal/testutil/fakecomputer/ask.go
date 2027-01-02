package fakecomputer

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const session = "test-personal-local-session"

// Server is whatever answers.
type Server interface{ Handler() http.Handler }

// Auth knows one person by a token of these tests, never by who runs them.
func Auth() authn.Config {
	return authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(session,
		"vrooli-onboarding:read", "vrooli-onboarding:write", "vrooli-onboarding:destructive",
	)}}
}

// Do asks as the person who sits at this computer.
func Do(t *testing.T, server Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "LocalSession "+session)
	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, req)
	return w
}

const LibraryService = "/vrooli.vrooli_onboarding.v1.library.LibraryService/"

func Call[T proto.Message](t *testing.T, server Server, method string, request proto.Message, answer T) (int, T) {
	t.Helper()
	body, err := protojson.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	w := Do(t, server, http.MethodPost, LibraryService+method, string(body))
	if w.Code != http.StatusOK {
		t.Logf("%s answered %d: %s", method, w.Code, w.Body.String())
	} else if err := protojson.Unmarshal(w.Body.Bytes(), answer); err != nil {
		t.Fatal(err)
	}
	return w.Code, answer
}

func ModeWish(id string, mode libraryv1.Mode) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: id, Mode: mode}}}
}

func AddWish(id string) *libraryv1.Wish {
	return &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: id}}}
}

func Plan(t *testing.T, server Server, wishes ...*libraryv1.Wish) *libraryv1.PlanChangeResponse {
	t.Helper()
	code, plan := Call(t, server, "PlanChange", &libraryv1.PlanChangeRequest{Target: "local", Wishes: wishes}, &libraryv1.PlanChangeResponse{})
	if code != http.StatusOK {
		t.Fatalf("PlanChange = %d", code)
	}
	return plan
}

// mustSayYes is for a test that is about what comes after.
func MustSayYes(t *testing.T, server Server, plan *libraryv1.PlanChangeResponse, key string) string {
	t.Helper()
	code, id := SayYes(t, server, plan, key)
	if code != http.StatusOK {
		t.Fatalf("the yes was refused with %d for %v", code, plan)
	}
	return id
}

func SayYes(t *testing.T, server Server, plan *libraryv1.PlanChangeResponse, key string) (int, string) {
	t.Helper()
	code, answer := Call(t, server, "ApplyChange", &libraryv1.ApplyChangeRequest{Target: "local", PlanId: plan.PlanId, PlanDigest: plan.PlanDigest, IdempotencyKey: key}, &libraryv1.ApplyChangeResponse{})
	return code, answer.GetChangeId()
}

func Follow(t *testing.T, server Server, id string) *libraryv1.GetChangeResponse {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, change := Call(t, server, "GetChange", &libraryv1.GetChangeRequest{Target: "local", ChangeId: id}, &libraryv1.GetChangeResponse{})
		if code != http.StatusOK {
			t.Fatalf("GetChange = %d", code)
		}
		if change.Finished {
			return change
		}
		if time.Now().After(deadline) {
			t.Fatalf("change %s did not finish: %v", id, change)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func ShelfOf(t *testing.T, server Server, id string) libraryv1.Shelf {
	t.Helper()
	_, answer := Call(t, server, "GetApp", &libraryv1.GetAppRequest{Target: "local", AppId: id}, &libraryv1.GetAppResponse{})
	return answer.GetDetail().GetApp().GetShelf()
}
