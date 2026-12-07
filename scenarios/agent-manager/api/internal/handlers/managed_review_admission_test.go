package handlers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

type managedReviewAdmissionReaderFake struct {
	err   error
	calls int
	args  [4]string
}

func (f *managedReviewAdmissionReaderFake) AdmitManagedReviewCreate(_ context.Context, sessionID, fingerprint, priorOwner, threadID string) error {
	f.calls++
	f.args = [4]string{sessionID, fingerprint, priorOwner, threadID}
	return f.err
}

func TestManagedReviewAdmissionReadRequiresDedicatedPeerAndExactCoordinates(t *testing.T) {
	valid := identity.Principal{Kind: identity.ActorService, Verified: true,
		Subject: ManagedReviewAdmissionRole.Principal("web-console"), Audience: ManagedReviewAdmissionRole.Audience,
		Scopes: []string{managedReviewAdmissionScope}}
	wrong := valid
	wrong.Subject = ManagedReviewTimerCallbackRole.Principal("web-console")
	cases := []struct {
		name      string
		principal identity.Principal
		body      string
		agent     bool
		want      int
	}{
		{name: "exact read", principal: valid, body: `{"web_console_session_id":"session","create_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, want: http.StatusOK},
		{name: "wrong peer", principal: wrong, body: `{"web_console_session_id":"session","create_fingerprint":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, want: http.StatusForbidden},
		{name: "missing fingerprint", principal: valid, body: `{"web_console_session_id":"session"}`, want: http.StatusBadRequest},
		{name: "unpaired recovery coordinates", principal: valid, body: `{"web_console_session_id":"session","create_fingerprint":"fingerprint","thread_id":"thread"}`, want: http.StatusBadRequest},
		{name: "unknown field", principal: valid, body: `{"web_console_session_id":"session","create_fingerprint":"fingerprint","run_id":"foreign"}`, want: http.StatusBadRequest},
		{name: "child identity mixed in", principal: valid, body: `{"web_console_session_id":"session","create_fingerprint":"fingerprint"}`, agent: true, want: http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader := &managedReviewAdmissionReaderFake{}
			router := mux.NewRouter()
			RegisterManagedReviewAdmission(router, reader)
			req := httptest.NewRequest(http.MethodPost, managedReviewAdmissionPath, bytes.NewBufferString(tc.body))
			req = req.WithContext(identity.WithPrincipal(req.Context(), tc.principal))
			if tc.agent {
				req.Header.Set(cliutil.HeaderAgentIdentityToken, "child-token")
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tc.want, w.Body.String())
			}
			if tc.want == http.StatusOK {
				want := [4]string{"session", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "", ""}
				if reader.calls != 1 || reader.args != want || !bytes.Contains(w.Body.Bytes(), []byte(`"research-desk-commission-manager"`)) {
					t.Fatalf("read calls=%d args=%#v response=%s", reader.calls, reader.args, w.Body.String())
				}
			} else if reader.calls != 0 {
				t.Fatalf("refused request reached owner %d times", reader.calls)
			}
		})
	}
}

func TestManagedReviewAdmissionReadRefusesOwnerMismatch(t *testing.T) {
	reader := &managedReviewAdmissionReaderFake{err: context.Canceled}
	router := mux.NewRouter()
	RegisterManagedReviewAdmission(router, reader)
	principal := identity.Principal{Kind: identity.ActorService, Verified: true,
		Subject: ManagedReviewAdmissionRole.Principal("web-console"), Audience: ManagedReviewAdmissionRole.Audience,
		Scopes: []string{managedReviewAdmissionScope}}
	req := httptest.NewRequest(http.MethodPost, managedReviewAdmissionPath,
		bytes.NewBufferString(`{"web_console_session_id":"session","create_fingerprint":"`+strings.Repeat("a", 64)+`"}`))
	req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusConflict || reader.calls != 1 {
		t.Fatalf("status=%d calls=%d body=%s", w.Code, reader.calls, w.Body.String())
	}
}
