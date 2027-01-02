package intents_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	handlers "content-desk/handlers/intents"
	"content-desk/internal/artifacts"
	localdb "content-desk/internal/database"
	internalintents "content-desk/internal/intents"
	"content-desk/internal/review"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
)

func TestWorkIntentOwnerHTTPWriteReadAndTombstoneFlow(t *testing.T) {
	ctx := context.Background()
	raw := dbtest.NewSQLite(t)
	db := database.NewFromPrimary(raw)
	require.NoError(t, database.EnsureSchemas(ctx, db,
		database.SchemaProviderFunc(localdb.SystemSchema),
		database.SchemaProviderFunc(artifacts.Schema),
		database.SchemaProviderFunc(internalintents.Schema),
		database.SchemaProviderFunc(review.Schema),
	))
	_, err := db.ExecContext(ctx, `INSERT INTO drafts (id,campaign_id,post_type_id,body,status,created_at,updated_at) VALUES ('draft-http-1','','dev-log','synthetic body','draft','2026-07-01T00:00:00Z','2026-07-01T00:00:00Z')`)
	require.NoError(t, err)
	repo := artifacts.NewSQLiteRepository(db)
	_, err = repo.UpdateBody(ctx, "draft-http-1", "synthetic body")
	require.NoError(t, err)
	current, err := repo.GetCurrentRevision(ctx, "draft-http-1")
	require.NoError(t, err)

	router := mux.NewRouter()
	authConfig := authn.Config{Providers: []authn.Provider{testCredentialProvider{scope: handlers.WorkIntentReadCapability, write: true}}}
	handlers.Module(db, authConfig).Mount(router)
	server := httptest.NewServer(withTestOperationAuthority(router))
	t.Cleanup(server.Close)
	client := &http.Client{Transport: testAuthorizationHeader{base: server.Client().Transport}}
	requestBody, err := json.Marshal(map[string]any{
		"id": "work-http-1", "draft_id": "draft-http-1", "expected_source_revision_id": current.RevisionID,
		"semantic_type": "review", "wanted_by_date": "2026-12-21", "time_zone": "America/New_York",
		"remaining_effort_minutes": 35, "portfolio_ref": map[string]string{"line_id": "O15", "milestone_id": "M3"},
		"idempotency_key": "http-work-1",
	})
	require.NoError(t, err)
	post := func() (intentsItem, int) {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/marketing/work-intents", strings.NewReader(string(requestBody)))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		requireExactWorkIntentItemKeys(t, body)
		var item intentsItem
		require.NoError(t, json.Unmarshal(body, &item))
		return item, resp.StatusCode
	}
	first, status := post()
	require.Equal(t, http.StatusOK, status)
	second, status := post()
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, first.ID, second.ID, "same operation replay returns the admitted owner intent")
	var storedEffort int
	var storedPortfolioRef string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT remaining_effort_minutes,portfolio_ref_json FROM marketing_work_intents WHERE id=?`, first.ID).Scan(&storedEffort, &storedPortfolioRef))
	require.Equal(t, 35, storedEffort, "source-owned effort remains durable")
	require.Contains(t, storedPortfolioRef, `"line_id":"O15"`, "source-owned Portfolio reference remains durable")

	response, err := client.Get(server.URL + "/api/v1/marketing/work-intents")
	require.NoError(t, err)
	snapshotBody, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	requireExactWorkIntentEnvelopeKeys(t, snapshotBody)
	var snapshot internalintents.WorkIntentEnvelope
	require.NoError(t, json.Unmarshal(snapshotBody, &snapshot))
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Equal(t, "marketing.work-intent", snapshot.Contract)
	require.Equal(t, "fresh", snapshot.Freshness)
	require.Equal(t, "complete", snapshot.Completeness)
	require.Len(t, snapshot.Items, 1)

	deleteURL := server.URL + "/api/v1/marketing/work-intents/" + first.ID + "?expected_revision=1&idempotency_key=http-withdraw-1"
	req, err := http.NewRequest(http.MethodDelete, deleteURL, nil)
	require.NoError(t, err)
	response, err = client.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	withdrawBody, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	requireExactWorkIntentItemKeys(t, withdrawBody)
	var tombstone intentsItem
	require.NoError(t, json.Unmarshal(withdrawBody, &tombstone))
	response.Body.Close()
	require.True(t, tombstone.Tombstone)

	response, err = client.Get(server.URL + "/api/v1/marketing/work-intents")
	require.NoError(t, err)
	snapshotBody, err = io.ReadAll(response.Body)
	require.NoError(t, err)
	requireExactWorkIntentEnvelopeKeys(t, snapshotBody)
	require.NoError(t, json.Unmarshal(snapshotBody, &snapshot))
	response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Len(t, snapshot.Items, 1, "withdrawn work remains in the owner projection as a tombstone")
	require.True(t, snapshot.Items[0].Tombstone)
}

func requireExactWorkIntentEnvelopeKeys(t *testing.T, body []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &fields))
	require.ElementsMatch(t, []string{"contract", "version", "source_id", "source_revision", "observed_at", "freshness", "completeness", "items"}, mapKeys(fields))
	var items []json.RawMessage
	require.NoError(t, json.Unmarshal(fields["items"], &items))
	require.Len(t, items, 1)
	requireExactWorkIntentItemKeys(t, items[0])
}

func requireExactWorkIntentItemKeys(t *testing.T, body []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &fields))
	require.ElementsMatch(t, []string{"id", "revision", "source_revision_id", "draft_id", "semantic_type", "status", "tombstone", "wanted_by_date", "time_zone", "observed_at", "owner_route", "completion_meaning"}, mapKeys(fields))
}

func mapKeys(fields map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	return keys
}

func TestWorkIntentReadRequiresVerifiedPrincipalAndReadCapability(t *testing.T) {
	for _, tc := range []struct {
		name       string
		config     authn.Config
		credential string
		wantStatus int
	}{
		{name: "auth configuration and credential absent", wantStatus: http.StatusUnauthorized},
		{name: "invalid credential", config: authn.Config{Providers: []authn.Provider{testCredentialProvider{scope: handlers.WorkIntentReadCapability}}}, credential: "Bearer invalid", wantStatus: http.StatusUnauthorized},
		{name: "verified principal lacks read capability", config: authn.Config{Providers: []authn.Provider{testCredentialProvider{scope: "content-desk:write"}}}, credential: "Bearer test-service-token", wantStatus: http.StatusForbidden},
		{name: "verified service principal has read capability", config: authn.Config{Providers: []authn.Provider{testCredentialProvider{scope: handlers.WorkIntentReadCapability}}}, credential: "Bearer test-service-token", wantStatus: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database.NewFromPrimary(dbtest.NewSQLite(t))
			require.NoError(t, database.EnsureSchemas(context.Background(), db,
				database.SchemaProviderFunc(localdb.SystemSchema),
				database.SchemaProviderFunc(artifacts.Schema),
				database.SchemaProviderFunc(internalintents.Schema),
				database.SchemaProviderFunc(review.Schema),
			))
			router := mux.NewRouter()
			handlers.Module(db, tc.config).Mount(router)
			server := httptest.NewServer(router)
			t.Cleanup(server.Close)
			req, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/marketing/work-intents", nil)
			require.NoError(t, err)
			if tc.credential != "" {
				req.Header.Set("Authorization", tc.credential)
			}
			response, err := server.Client().Do(req)
			require.NoError(t, err)
			defer response.Body.Close()
			require.Equal(t, tc.wantStatus, response.StatusCode)
			if response.StatusCode == http.StatusOK {
				var snapshot internalintents.WorkIntentEnvelope
				require.NoError(t, json.NewDecoder(response.Body).Decode(&snapshot))
				require.Equal(t, "marketing.work-intent", snapshot.Contract)
				require.Equal(t, "complete", snapshot.Completeness)
			}
		})
	}
}

func TestWorkIntentMutationRequiresExactOperationAuthority(t *testing.T) {
	for _, tc := range []struct {
		name            string
		withAuthority   bool
		requestObjectID string
		scope           string
	}{
		{name: "service scope without operation authority", scope: handlers.WorkIntentWriteCapability},
		{name: "write authority without write capability", withAuthority: true, scope: handlers.WorkIntentReadCapability},
		{name: "operation authority bound to another object", withAuthority: true, requestObjectID: "work-other", scope: handlers.WorkIntentWriteCapability},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := database.NewFromPrimary(dbtest.NewSQLite(t))
			require.NoError(t, database.EnsureSchemas(context.Background(), db,
				database.SchemaProviderFunc(localdb.SystemSchema),
				database.SchemaProviderFunc(artifacts.Schema),
				database.SchemaProviderFunc(internalintents.Schema),
				database.SchemaProviderFunc(review.Schema),
			))
			router := mux.NewRouter()
			authConfig := authn.Config{Providers: []authn.Provider{testCredentialProvider{scope: tc.scope}}}
			handlers.Module(db, authConfig).Mount(router)
			var next http.Handler = router
			if tc.withAuthority {
				next = withTestOperationAuthority(router)
			}
			server := httptest.NewServer(next)
			t.Cleanup(server.Close)
			id := "work-http-1"
			if tc.requestObjectID != "" {
				id = tc.requestObjectID
			}
			body, err := json.Marshal(map[string]any{
				"id": id, "draft_id": "draft-not-read", "expected_source_revision_id": "rev-not-read",
				"semantic_type": "review", "idempotency_key": "auth-guard-operation",
			})
			require.NoError(t, err)
			req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/marketing/work-intents", strings.NewReader(string(body)))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer test-service-token")
			response, err := server.Client().Do(req)
			require.NoError(t, err)
			defer response.Body.Close()
			require.Equal(t, http.StatusForbidden, response.StatusCode)
		})
	}
}

type intentsItem struct {
	ID        string `json:"id"`
	Tombstone bool   `json:"tombstone"`
}

type testCredentialProvider struct {
	scope string
	write bool
}

func (testCredentialProvider) Source() identity.AuthSource {
	return identity.SourceScenarioAuthenticator
}
func (p testCredentialProvider) VerifyRequest(_ context.Context, req *http.Request) (identity.Principal, error) {
	credential := req.Header.Get("Authorization")
	if credential == "" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, identity.SourceScenarioAuthenticator)
	}
	if credential != "Bearer test-service-token" {
		return identity.Principal{}, identity.NewFailure(identity.FailureInvalid, identity.SourceScenarioAuthenticator)
	}
	scopes := []string{p.scope}
	if p.write {
		scopes = append(scopes, handlers.WorkIntentWriteCapability)
	}
	return identity.Principal{Kind: identity.ActorService, Subject: "portfolio-reader-test", Verified: true, Source: identity.SourceScenarioAuthenticator, Scopes: scopes}, nil
}

type testAuthorizationHeader struct{ base http.RoundTripper }

func (t testAuthorizationHeader) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header = req.Header.Clone()
	clone.Header.Set("Authorization", "Bearer test-service-token")
	return t.base.RoundTrip(clone)
}

type exactTestOperationAuthority struct{}

func (exactTestOperationAuthority) AuthorizeOperation(_ context.Context, _ identity.Principal, capability, operation, target string) error {
	if capability != handlers.WorkIntentWriteCapability || target != "content-desk:work-intent/work-http-1" ||
		(operation != "content-desk.work-intent.save" && operation != "content-desk.work-intent.withdraw") {
		return authn.ErrOperation
	}
	return nil
}

func withTestOperationAuthority(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := authn.WithRequestOperationAuthority(r.Context(), exactTestOperationAuthority{})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
