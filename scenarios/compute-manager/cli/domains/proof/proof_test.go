package proof

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

type typist struct {
	away  bool
	asked []string
}

func (p *typist) Present() bool { return !p.away }
func (p *typist) Tell(string)   {}
func (p *typist) Ask(question string, _ bool) (string, error) {
	p.asked = append(p.asked, question)
	return map[string]string{"Email: ": "o@example.test", "Password: ": "right", "Authenticator code: ": "123456"}[question], nil
}

// api refuses a call without the session and signs in with a second factor.
func api(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Path == "/api/v1/auth/sign-in" && !strings.Contains(string(body), "123456"):
			_, _ = io.WriteString(w, `{"state":"code_needed","challenge":"c"}`)
		case r.URL.Path == "/api/v1/auth/sign-in":
			http.SetCookie(w, &http.Cookie{Name: "vrooli_access_token", Value: "session"})
			_, _ = io.WriteString(w, `{"state":"proven"}`)
		case r.Header.Get("Authorization") != "Bearer session":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			_, _ = w.Write(body)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func call(t *testing.T, c *client, url string) (int, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, url+"/p.S/Spend", strings.NewReader("the order"))
	if err != nil {
		t.Fatal(err)
	}
	response, err := c.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

func TestAsksThePersonOnceAndRepeatsTheSameCall(t *testing.T) {
	t.Setenv(cliutil.EnvIdentityToken, "")
	server, who := api(t), &typist{}
	c := &client{next: server.Client(), root: func() string { return server.URL }, person: who}
	for range 2 {
		if status, body := call(t, c, server.URL); status != http.StatusOK || body != "the order" {
			t.Fatalf("%d %q", status, body)
		}
	}
	if len(who.asked) != 3 {
		t.Fatalf("asked %v", who.asked)
	}
}

func TestNeverAsksAnAgentOrWithoutATerminal(t *testing.T) {
	server := api(t)
	for name, agent := range map[string]string{"an agent": "token", "no terminal": ""} {
		t.Setenv(cliutil.EnvIdentityToken, agent)
		who := &typist{away: agent == ""}
		c := &client{next: server.Client(), root: func() string { return server.URL }, person: who}
		if status, _ := call(t, c, server.URL); status != http.StatusUnauthorized || len(who.asked) != 0 {
			t.Errorf("%s: %d, asked %v", name, status, who.asked)
		}
	}
}
