package office

import (
	"database/sql"
	listinghandler "deployment-manager/handlers/listing"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/office"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	"encoding/json"
	"fmt"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newOfficeRouter(t *testing.T) (*mux.Router, *office.Service) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(office.Schema() + shops.Schema() + shopper.Schema() + listing.Schema())
	require.NoError(t, err)
	s := office.New(db, nil)
	r := mux.NewRouter()
	Register(r, s)
	listinghandler.New(listing.New(db)).WithPermissions(s.Permit).RegisterRoutes(r)
	return r, s
}

func operatorPrincipal() identity.Principal {
	return identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true, Scopes: []string{authz.WriteCapability, authz.ReadCapability}}
}

func agentPrincipal() identity.Principal {
	return identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true,
		Scopes: []string{authz.WriteCapability, authz.ReadCapability},
		Grant:  &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"deployment.manage"}, Targets: []string{"deployment-manager:*"}, ExpiresAt: time.Now().Add(time.Hour)}}
}

func request(r *mux.Router, method, path, body string, p identity.Principal) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
	req = req.WithContext(identity.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// An agent's Office edit is no longer a dead end: it becomes a proposal the
// operator approves. The final record stays operator-owned, and a proposal the
// operator has overtaken is refused rather than silently applied.
func TestOfficeAgentProposesAndOperatorApproves(t *testing.T) {
	r, s := newOfficeRouter(t)
	operator, agent := operatorPrincipal(), agentPrincipal()

	rec := request(r, "PUT", "office", `{"kind":"rule","id":"price","value":"go","revision":0}`, agent)
	require.Equal(t, 202, rec.Code, rec.Body.String())
	var first office.Proposal
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &first))
	require.Equal(t, office.ProposalPending, first.State)

	// Office is unchanged until the operator decides.
	view, err := s.View(t.Context())
	require.NoError(t, err)
	require.Equal(t, "ask", view.Rules["price"])
	require.Len(t, view.Proposals, 1)

	// An agent cannot approve its own proposal.
	rec = request(r, "POST", fmt.Sprintf("office/proposals/%d/approve", first.ID), "", agent)
	require.Equal(t, 403, rec.Code, rec.Body.String())

	// The operator approves it; now it applies.
	rec = request(r, "POST", fmt.Sprintf("office/proposals/%d/approve", first.ID), "", operator)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	view, err = s.View(t.Context())
	require.NoError(t, err)
	require.Equal(t, "go", view.Rules["price"])
	require.Equal(t, office.ProposalApproved, view.Proposals[0].State)

	// A proposal the operator has since overtaken is refused, not applied.
	rec = request(r, "PUT", "office", `{"kind":"rule","id":"price","value":"ask","revision":1}`, agent)
	require.Equal(t, 202, rec.Code, rec.Body.String())
	var stale office.Proposal
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stale))
	rec = request(r, "PUT", "office", `{"kind":"rule","id":"pack","value":"ask","revision":1}`, operator)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	rec = request(r, "POST", fmt.Sprintf("office/proposals/%d/approve", stale.ID), "", operator)
	require.Equal(t, 409, rec.Code, rec.Body.String())
	view, err = s.View(t.Context())
	require.NoError(t, err)
	require.Equal(t, "go", view.Rules["price"], "a stale price proposal must not land")
}

// An operator can still apply an edit directly, and an agent may reject a
// proposal without changing Office.
func TestOfficeOperatorAppliesDirectlyAndAgentRejectsItsProposal(t *testing.T) {
	r, s := newOfficeRouter(t)
	operator, agent := operatorPrincipal(), agentPrincipal()

	rec := request(r, "PUT", "office", `{"kind":"seller","seller":{"kind":"me","name":"Test Seller"},"revision":0}`, operator)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	view, err := s.View(t.Context())
	require.NoError(t, err)
	require.Equal(t, "Test Seller", view.Seller.Name)

	rec = request(r, "PUT", "office", `{"kind":"seller","seller":{"kind":"me","name":"Proposed Seller"},"revision":1}`, agent)
	require.Equal(t, 202, rec.Code, rec.Body.String())
	var proposed office.Proposal
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &proposed))

	// Rejecting leaves the operator's record intact.
	rec = request(r, "POST", fmt.Sprintf("office/proposals/%d/reject", proposed.ID), "", operator)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	var rejected office.Proposal
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rejected))
	require.Equal(t, office.ProposalRejected, rejected.State)
	view, err = s.View(t.Context())
	require.NoError(t, err)
	require.Equal(t, "Test Seller", view.Seller.Name)
}

// A price change is a draft the agent may save even under `price: ask`; the
// live price is gated by the operator's release decision instead. Answers stay
// a human attestation.
func TestAgentMayDraftPriceButNotAnswers(t *testing.T) {
	r, _ := newOfficeRouter(t)
	agent := agentPrincipal()

	rec := request(r, "PUT", "shops/listing", `{"app":"hidden-fixture","price":{"monthly_cents":700}}`, agent)
	require.Equal(t, 200, rec.Code, rec.Body.String())

	rec = request(r, "PUT", "shops/listing", `{"app":"hidden-fixture","revision":1,"facts":{"collect":{"source":"operator","value":"Nothing"}}}`, agent)
	require.Equal(t, 403, rec.Code, rec.Body.String())
}
