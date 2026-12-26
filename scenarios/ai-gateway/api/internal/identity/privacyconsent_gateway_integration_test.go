package identity_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/database"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing/routing_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	_ "modernc.org/sqlite"

	consentHTTP "ai-gateway/handlers/privacyconsent"
	routingHTTP "ai-gateway/handlers/routing"
	gatewayidentity "ai-gateway/internal/identity"
	"ai-gateway/internal/privacyconsent"
	"ai-gateway/internal/providers"
	providerMocks "ai-gateway/internal/providers/mocks"
	internalrouting "ai-gateway/internal/routing"
)

// This crosses the same boundaries as the running Gateway: API Core verifies
// an LPBS-signed account token, the consent HTTP handler derives the owner from
// that principal, SQLite persists the opaque receipt digest, and Connect
// routing checks it immediately before dispatch to a fake provider.
func TestGatewayConsentLifecycleAndDispatchAcrossVerifiedHTTPBoundary(t *testing.T) {
	ctx := context.Background()
	clock := time.Now().UTC().Truncate(time.Second)
	provider, newToken := consentIssuer(t)
	identityConfig := provider.ConsentAuthentication()
	aliceSubject := "fixture-account-alice-" + randomConsentTestID(t)
	bobSubject := "fixture-account-bob-" + randomConsentTestID(t)
	aliceToken := newToken(aliceSubject, "alice@fixture.invalid")
	bobToken := newToken(bobSubject, "bob@fixture.invalid")

	dbPath := filepath.Join(t.TempDir(), "ai-gateway-consent.sqlite")
	openDB := func() *sql.DB {
		db, openErr := sql.Open("sqlite", dbPath)
		require.NoError(t, openErr)
		db.SetMaxOpenConns(1)
		require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(internalrouting.Schema)))
		return db
	}
	db := openDB()
	consentStore, err := privacyconsent.New(db, func() time.Time { return clock })
	require.NoError(t, err)

	runner := &providerMocks.FakeRunner{
		Results: map[string]providers.Result{
			"fixture-openrouter policy roles --json": {
				Stdout: `{"roles":[{"role":"chat.default","model":"fixture/openrouter","required_capabilities":["generate","chat"],"locality":"remote"}]}`,
			},
			"fixture-openrouter policy resolve --role chat.default --json": {
				Stdout: `{"role":"chat.default","model":"fixture/openrouter"}`,
			},
		},
		DefaultOK: true,
		Default:   providers.Result{Stdout: `{"response":"fake OpenRouter response","eval_count":3}`},
	}
	service := internalrouting.NewService(
		[]providers.Adapter{{Provider: providers.ProviderOpenRouter, CommandName: "fixture-openrouter", Locality: "remote", Runner: runner}},
		internalrouting.NewSQLRepository(db),
		internalrouting.WithRemoteConsentVerifier(consentStore),
	)
	api := newConsentGatewayHTTPServer(t, db, consentStore, service, identityConfig)
	t.Cleanup(api.Close)

	grant := issueConsentGrant(t, api.Client(), api.URL, aliceToken, "own-key", 90)
	creditsGrant := issueConsentGrant(t, api.Client(), api.URL, aliceToken, "vrooli-credits", 90)
	revokedGrant := issueConsentGrant(t, api.Client(), api.URL, aliceToken, "own-key", 90)
	expiredReceipt, _, err := consentStore.Grant(ctx, aliceSubject, "own-key", time.Minute)
	require.NoError(t, err)
	revokeResponse := sendConsentRequest(t, api.Client(), http.MethodDelete, api.URL+"/api/v1/ai/privacy-consent/"+revokedGrant.Grant.ID, aliceToken, "", "")
	require.Equal(t, http.StatusNoContent, revokeResponse.StatusCode)
	_ = mustReadBody(t, revokeResponse)
	require.Empty(t, listConsentGrants(t, api.Client(), api.URL, bobToken))
	denied := sendConsentRequest(t, api.Client(), http.MethodDelete, api.URL+"/api/v1/ai/privacy-consent/"+grant.Grant.ID, bobToken, "", "")
	require.Equal(t, http.StatusNotFound, denied.StatusCode)
	_ = mustReadBody(t, denied)
	listedBeforeRestart := listConsentGrants(t, api.Client(), api.URL, aliceToken)
	require.Contains(t, grantIDs(listedBeforeRestart), grant.Grant.ID)
	require.Contains(t, grantIDs(listedBeforeRestart), revokedGrant.Grant.ID)
	require.NotContains(t, mustReadBody(t, sendConsentRequest(t, api.Client(), http.MethodGet, api.URL+"/api/v1/ai/privacy-consent", aliceToken, "", "")), grant.Receipt, "list must never return a bearer receipt")
	api.Close()
	require.NoError(t, db.Close())

	// Reopen the file-backed store and mount the production HTTP handlers again.
	// The grants and revocation state must survive this process-like boundary.
	clock = clock.Add(2 * time.Minute)
	db = openDB()
	consentStore, err = privacyconsent.New(db, func() time.Time { return clock })
	require.NoError(t, err)
	service = internalrouting.NewService(
		[]providers.Adapter{{Provider: providers.ProviderOpenRouter, CommandName: "fixture-openrouter", Locality: "remote", Runner: runner}},
		internalrouting.NewSQLRepository(db),
		internalrouting.WithRemoteConsentVerifier(consentStore),
	)
	api = newConsentGatewayHTTPServer(t, db, consentStore, service, identityConfig)
	t.Cleanup(func() { _ = db.Close() })
	t.Cleanup(api.Close)

	listedAfterRestart := listConsentGrants(t, api.Client(), api.URL, aliceToken)
	require.Contains(t, grantIDs(listedAfterRestart), grant.Grant.ID, "issued grant must persist across DB reopen")
	require.Contains(t, grantIDs(listedAfterRestart), revokedGrant.Grant.ID, "revoked grant record must persist")
	for _, item := range listedAfterRestart {
		if item.ID == revokedGrant.Grant.ID {
			require.NotNil(t, item.RevokedAt, "revocation must persist across DB reopen")
		}
	}

	client := routingconnect.NewRoutingServiceClient(api.Client(), api.URL)
	request := func(token, source, receipt string, privacy sharedv1.PrivacyClass) *connect.Request[routingv1.ExecuteRouteRequest] {
		r := connect.NewRequest(&routingv1.ExecuteRouteRequest{
			Request: &sharedv1.GatewayRequest{
				Kind: sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION, Role: "chat.default",
				Profile: sharedv1.Profile_PROFILE_REMOTE_ONLY, PrivacyClass: privacy,
				PrivacyProvenance: "consent_gateway_integration_test.signed_fixture",
				Scenario:          "consent-fixture", Operation: "confidential-test", RequestId: randomConsentTestID(t), MaxOutputTokens: 16,
			},
			InputText: "fixture confidential prompt",
		})
		r.Header().Set("Authorization", "Bearer "+token)
		r.Header().Set("X-Vrooli-AI-Source", source)
		if receipt != "" {
			r.Header().Set("X-Vrooli-AI-Consent-Grant", receipt)
		}
		return r
	}
	dispatches := func() int {
		count := 0
		for _, command := range runner.Commands {
			if strings.Contains(command.String(), " generate ") {
				count++
			}
		}
		return count
	}
	execute := func(token, source, receipt string, privacy sharedv1.PrivacyClass) *routingv1.ExecuteRouteResponse {
		resp, callErr := client.ExecuteRoute(ctx, request(token, source, receipt, privacy))
		require.NoError(t, callErr)
		return resp.Msg
	}
	assertRefusedBeforeDispatch := func(name, token, source, receipt string) {
		t.Run(name, func(t *testing.T) {
			before := dispatches()
			resp := execute(token, source, receipt, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL)
			require.NotEqual(t, "succeeded", resp.GetEvidence().GetStatus())
			require.Equal(t, before, dispatches(), "invalid or mismatched consent must be refused before fake provider dispatch")
		})
	}

	assertRefusedBeforeDispatch("missing receipt", aliceToken, "own-key", "")
	assertRefusedBeforeDispatch("forged receipt", aliceToken, "own-key", strings.Repeat("x", 48))
	assertRefusedBeforeDispatch("wrong user", bobToken, "own-key", grant.Receipt)
	assertRefusedBeforeDispatch("wrong source", aliceToken, "own-key", creditsGrant.Receipt)
	assertRefusedBeforeDispatch("expired grant", aliceToken, "own-key", expiredReceipt)
	assertRefusedBeforeDispatch("revoked grant", aliceToken, "own-key", revokedGrant.Receipt)

	beforeValid := dispatches()
	valid := execute(aliceToken, "own-key", grant.Receipt, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL)
	require.Equal(t, "succeeded", valid.GetEvidence().GetStatus())
	require.Equal(t, providers.ProviderOpenRouter, valid.GetEvidence().GetSelectedProvider())
	require.Equal(t, beforeValid+1, dispatches(), "valid consent may dispatch once to the selected fake source")

	beforeSecret := dispatches()
	secret := execute(aliceToken, "own-key", grant.Receipt, sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET)
	require.NotEqual(t, "succeeded", secret.GetEvidence().GetStatus())
	require.Equal(t, beforeSecret, dispatches(), "SECRET remains local-only even with a valid grant")
}

type consentGrantResponse struct {
	Grant   privacyconsent.Grant `json:"grant"`
	Receipt string               `json:"receipt"`
}

func newConsentGatewayHTTPServer(t *testing.T, db *sql.DB, store *privacyconsent.Store, service *internalrouting.Service, identityConfig authn.Config) *httptest.Server {
	t.Helper()
	router := mux.NewRouter()
	consentHandler := consentHTTP.New(store)
	router.Handle("/api/v1/ai/privacy-consent", consentHandler)
	router.PathPrefix("/api/v1/ai/privacy-consent/").Handler(consentHandler)
	routingHTTP.Module(routingHTTP.Deps{DB: db, Service: service}).Mount(router)
	return httptest.NewServer(authn.Middleware(identityConfig)(router))
}

func issueConsentGrant(t *testing.T, client *http.Client, baseURL, token, source string, lifetimeDays int) consentGrantResponse {
	t.Helper()
	body, err := json.Marshal(map[string]any{"source": source, "lifetime_days": lifetimeDays})
	require.NoError(t, err)
	response := sendConsentRequest(t, client, http.MethodPost, baseURL+"/api/v1/ai/privacy-consent", token, "application/json", string(body))
	responseBody := mustReadBody(t, response)
	require.Equal(t, http.StatusCreated, response.StatusCode, responseBody)
	var result consentGrantResponse
	require.NoError(t, json.Unmarshal([]byte(responseBody), &result))
	require.NotEmpty(t, result.Grant.ID)
	require.NotEmpty(t, result.Receipt)
	return result
}

func listConsentGrants(t *testing.T, client *http.Client, baseURL, token string) []privacyconsent.Grant {
	t.Helper()
	response := sendConsentRequest(t, client, http.MethodGet, baseURL+"/api/v1/ai/privacy-consent", token, "", "")
	responseBody := mustReadBody(t, response)
	require.Equal(t, http.StatusOK, response.StatusCode)
	var result struct {
		Grants []privacyconsent.Grant `json:"grants"`
	}
	require.NoError(t, json.Unmarshal([]byte(responseBody), &result))
	return result.Grants
}

func grantIDs(grants []privacyconsent.Grant) []string {
	ids := make([]string, 0, len(grants))
	for _, grant := range grants {
		ids = append(ids, grant.ID)
	}
	return ids
}

func sendConsentRequest(t *testing.T, client *http.Client, method, url, token, contentType, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	response, err := client.Do(req)
	require.NoError(t, err)
	return response
}

func mustReadBody(t *testing.T, response *http.Response) string {
	t.Helper()
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return string(body)
}

func randomConsentTestID(t *testing.T) string {
	t.Helper()
	var value [12]byte
	_, err := rand.Read(value[:])
	require.NoError(t, err)
	return fmt.Sprintf("%x", value[:])
}

func consentIssuer(t *testing.T) (*gatewayidentity.LPBSConsumerProvider, func(string, string) string) {
	t.Helper()
	issuer := "https://lpbs.consent-fixture.invalid"

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	signer, err := consumeridentity.NewSigner("consent-fixture-key", privateKey, issuer, time.Hour)
	require.NoError(t, err)
	jwks, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &privateKey.PublicKey}).JWKS()
	require.NoError(t, err)
	provider := gatewayidentity.NewLPBSConsumerProviderWithCache(issuer, consumeridentity.NewCache(issuer, 0, time.Hour, func(*http.Request) ([]byte, error) { return jwks, nil }))

	newToken := func(subject, email string) string {
		token, _, signErr := signer.Sign(consumeridentity.Claims{UserID: subject, Subject: subject, SessionID: randomConsentTestID(t), Audience: consumeridentity.Audience{"scenario:ai-gateway"}, Email: email})
		require.NoError(t, signErr)
		return token
	}
	return provider, newToken
}
