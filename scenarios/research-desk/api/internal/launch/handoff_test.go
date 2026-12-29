package launch

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

func TestHandoffAdmissionSnapshot(t *testing.T) {
	packet := []byte(`{"commission_id":"window","spec":{"handoffs":[{"topic":"a","producer":"A1","consumers":["A2"],"checks":["first"]},{"topic":"a","producer":"A3","consumers":["A2"],"checks":["second"]}]},"plan":{"rows":[{"topic":"a","ws":"A1","result_contract":{}},{"topic":"a","ws":"A2","result_contract":{}},{"topic":"a","ws":"A3","result_contract":{}}]}}`)
	contracts, err := packetAdmissionContracts(packet)
	if err != nil || len(contracts) != 4 {
		t.Fatalf("contracts %v, %v", contracts, err)
	}
	got := contracts[3]
	want := fmt.Sprintf(`{"commission_id":"window","packet_sha256":"%x","consumers":["research:a:A2"]}`, sha256.Sum256(packet))
	if got.ContractID != "research-handoffs:v1" || string(got.JSONSnapshot) != want || got.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(want))) {
		t.Fatalf("wrong manifest %+v", got)
	}
	if _, err := packetAdmissionContracts([]byte(strings.Replace(string(packet), "A2", "A4", 1))); err == nil {
		t.Fatal("accepted missing consumer")
	}
}

func TestManagedHandoff(t *testing.T) {
	peer := identity.Principal{Kind: identity.ActorService, Subject: "agent-manager-research-desk", Verified: true, Source: identity.SourceScenarioAuthenticator, Audience: "scenario-authenticator:research-desk", ExpiresAt: time.Now().Add(time.Minute), Scopes: []string{"research-desk:read"}}
	hash := strings.Repeat("b", 64)
	body := `{"commission_id":"window","packet_sha256":"` + hash + `","contract_id":"research:a:A2"}`
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"unauthorized", body, 403}, {"extra", body + "{}", 400}, {"invalid", strings.Replace(body, "A2", "../A2", 1), 400}, {"missing", body, 503}, {"held", body, 412}, {"ready", body, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &ManagedHTTP{}
			calls := 0
			if tc.name != "missing" {
				m.VerifyHandoff = func(_ context.Context, c, topic, ws, digest string) error {
					calls++
					if c != "window" || topic != "a" || ws != "A2" || digest != hash {
						t.Fatal("wrong owner selectors")
					}
					if tc.name == "held" {
						return fmt.Errorf("held")
					}
					return nil
				}
			}
			req := httptest.NewRequest("POST", ManagedHandoffPath, strings.NewReader(tc.body))
			if tc.name != "unauthorized" {
				req = req.WithContext(identity.WithPrincipal(req.Context(), peer))
			}
			w := httptest.NewRecorder()
			m.Handoff(w, req)
			if w.Code != tc.status || strings.TrimSpace(w.Body.String()) != fmt.Sprintf(`{"ready":%t}`, tc.status == 200) || (calls == 1) != (tc.status == 200 || tc.status == 412) {
				t.Fatalf("response %d %s calls %d", w.Code, w.Body, calls)
			}
		})
	}
}
