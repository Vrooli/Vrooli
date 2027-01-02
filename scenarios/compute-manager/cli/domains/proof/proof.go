// Package proof gets the owner's proof for a command that spends money: the
// same password sign-in the pages use. It is asked for at the terminal when a
// command needs it, and kept only as long as the command runs, because a stored
// session would be one that any program on this computer could use.
package proof

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	"golang.org/x/term"
)

// NewConnectHTTPClient is cli-core's client, able to ask for the proof.
func NewConnectHTTPClient(core *cliapp.ScenarioApp) (connect.HTTPClient, string) {
	next, base := cliapp.NewConnectHTTPClient(core)
	return &client{next: next, root: core.APIRootBase, person: &terminal{os.Stdin, os.Stderr}}, base
}

// person is whoever is at the terminal.
type person interface {
	// Present is false when nobody can be asked.
	Present() bool
	Ask(question string, secret bool) (string, error)
	Tell(line string)
}

type client struct {
	next   connect.HTTPClient
	root   func() string
	person person

	mu    sync.Mutex
	token string
}

func (c *client) Do(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
		_ = r.Body.Close()
	}
	send := func() (*http.Response, error) {
		next := r.Clone(r.Context())
		if body != nil {
			next.Body, next.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		}
		if c.token != "" {
			next.Header.Set("Authorization", "Bearer "+c.token)
		}
		return c.next.Do(next)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	response, err := send()
	// An agent is never asked: it must not pass as a person.
	if err != nil || response.StatusCode != http.StatusUnauthorized || c.token != "" || os.Getenv(cliutil.EnvIdentityToken) != "" {
		return response, err
	}
	if !c.person.Present() {
		c.person.Tell("This needs proof that it is you: run it yourself in a terminal, and it asks for your Vrooli password.")
		return response, nil
	}
	c.person.Tell("This needs proof that it is you: your Vrooli password. It is not stored.")
	if err := c.signIn(r); err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	_ = response.Body.Close()
	return send()
}

func (c *client) signIn(r *http.Request) error {
	email, err := c.person.Ask("Email: ", false)
	if err != nil {
		return err
	}
	password, err := c.person.Ask("Password: ", true)
	if err != nil {
		return err
	}
	sent := map[string]string{"email": email, "password": password}
	for range 2 {
		raw, err := json.Marshal(sent)
		if err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, strings.TrimRight(c.root(), "/")+"/api/v1/auth/sign-in", bytes.NewReader(raw))
		if err != nil {
			return err
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := c.next.Do(request)
		if err != nil {
			return err
		}
		var answer struct{ State, Challenge, Error string }
		err = json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(&answer)
		_ = response.Body.Close()
		if err != nil {
			return fmt.Errorf("sign in: %s", response.Status)
		}
		switch answer.State {
		case "proven":
			for _, cookie := range response.Cookies() {
				if cookie.Name == "vrooli_access_token" {
					c.token = cookie.Value
					c.person.Tell("Signed in with your password.")
					return nil
				}
			}
			return errors.New("sign in: no session came back")
		case "code_needed":
			code, err := c.person.Ask("Authenticator code: ", true)
			if err != nil {
				return err
			}
			sent["code"], sent["challenge"] = code, answer.Challenge
		case "not_owner":
			return errors.New("that account does not run this installation")
		case "unavailable":
			return errors.New("the sign-in app (scenario-authenticator) is not answering")
		default:
			return errors.New(answer.Error)
		}
	}
	return errors.New("the code was not accepted")
}

type terminal struct {
	in  *os.File
	out io.Writer
}

func (t *terminal) Present() bool    { return term.IsTerminal(int(t.in.Fd())) }
func (t *terminal) Tell(line string) { fmt.Fprintln(t.out, line) }

func (t *terminal) Ask(question string, secret bool) (string, error) {
	fmt.Fprint(t.out, question)
	if secret {
		raw, err := term.ReadPassword(int(t.in.Fd()))
		fmt.Fprintln(t.out)
		return string(raw), err
	}
	line, err := bufio.NewReader(t.in).ReadString('\n')
	return strings.TrimSpace(line), err
}
