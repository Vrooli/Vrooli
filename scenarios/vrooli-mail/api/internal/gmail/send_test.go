package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type tokenFixture struct{ binding string }

func (t *tokenFixture) GmailSendToken(_ context.Context, binding string) (string, error) {
	t.binding = binding
	return "fixture-token", nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSendRequestUsesBoundTokenAndExactRawMessage(t *testing.T) {
	token := &tokenFixture{}
	calls := 0
	raw := []byte("From: a@example.test\r\n\r\nfixture")
	sender := Sender{Tokens: token, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != sendURL || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer fixture-token" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		var body struct {
			Raw      string `json:"raw"`
			ThreadID string `json:"threadId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		decoded, err := base64.RawURLEncoding.DecodeString(body.Raw)
		if err != nil || string(decoded) != string(raw) || body.ThreadID != "thread" {
			t.Fatalf("message payload: %q %q %v", decoded, body.ThreadID, err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"message","threadId":"thread"}`))}, nil
	})}
	receipt, err := sender.Submit(context.Background(), "binding", "thread", raw)
	if err != nil || receipt.MessageID != "message" || receipt.ThreadID != "thread" || token.binding != "binding" || calls != 1 {
		t.Fatalf("receipt=%+v calls=%d err=%v", receipt, calls, err)
	}
}

func TestSendTreatsAllUncertainResponsesAsErrorsWithoutRetry(t *testing.T) {
	for name, fixture := range map[string]struct {
		status int
		body   string
		err    error
	}{"timeout": {err: errors.New("lost")}, "redirect": {status: 307}, "provider failure": {status: 503}, "bad success": {status: 200, body: `{}`}, "invalid JSON": {status: 200, body: `{`}, "oversized": {status: 200, body: strings.Repeat("x", maxResponseBytes+1)}} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			s := Sender{Tokens: &tokenFixture{}, Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				calls++
				if fixture.err != nil {
					return nil, fixture.err
				}
				return &http.Response{StatusCode: fixture.status, Body: io.NopCloser(strings.NewReader(fixture.body))}, nil
			})}
			receipt, err := s.Submit(context.Background(), "binding", "", []byte("message"))
			if !errors.Is(err, ErrSendResponse) || receipt.Rejected || calls != 1 {
				t.Fatalf("receipt %+v calls %d err %v", receipt, calls, err)
			}
		})
	}
}
