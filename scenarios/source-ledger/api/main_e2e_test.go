//go:build e2e

package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/boottest"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	journal "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal/journal_v1connect"
	recallv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall"
	recall "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopes "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Verify this API entry point serves its own healthy response and terminates.
func TestE2E_BinaryBootsAndServesHealth(t *testing.T) {
	boottest.Run(t, boottest.Config{
		Service: "source-ledger-api",
		Variant: fmt.Sprintf("boot-test-%d", os.Getpid()),
		Env:     []string{"VROOLI_RESEARCH_HOME=" + t.TempDir(), "VROOLI_VARIANT_DEPENDENCIES=search-hub,ai-gateway"},
	})
}

func TestE2E_PrivateMemoryAndSharedProxyDuringOutages(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("OS-private owner transport unavailable")
	}
	variant := fmt.Sprintf("private-test-%d", os.Getpid())
	boottest.Run(t, boottest.Config{
		Service: "source-ledger-api",
		Variant: variant,
		Env: []string{
			"VROOLI_RESEARCH_HOME=" + t.TempDir(),
			"VROOLI_MEMORY_TEAM_ACCESS=true",
			"VROOLI_AUTH_PROVIDERS=unavailable-test-provider",
			"VROOLI_VARIANT_DEPENDENCIES=search-hub,ai-gateway",
		},
		AfterHealthy: func(ctx context.Context, publicURL string) error {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			client := &http.Client{
				Transport: localhttp.NewTransport(cliutil.InstanceSlug("source-ledger", variant), false),
				Timeout:   5 * time.Second,
			}
			scopesClient := scopes.NewScopesServiceClient(client, localhttp.BaseURL)
			personal, err := scopesClient.GetCorpusAccess(ctx, connect.NewRequest(&scopesv1.GetCorpusAccessRequest{}))
			if err != nil || personal.Msg.GetPolicy().GetMode() != "local-personal" {
				return fmt.Errorf("read default personal scope: %v", err)
			}
			journalClient := journal.NewJournalServiceClient(client, localhttp.BaseURL)
			const evidence = "The nuthatch calibration uses a copper standard."
			appended, err := journalClient.AppendEntry(ctx, connect.NewRequest(&journalv1.AppendEntryRequest{Body: evidence}))
			if err != nil || appended.Msg.GetEntry().GetId() == "" {
				return fmt.Errorf("private append with dependencies offline: %v", err)
			}
			recallClient := recall.NewRecallServiceClient(client, localhttp.BaseURL)
			recalled, err := recallClient.Recall(ctx, connect.NewRequest(&recallv1.RecallRequest{Query: "nuthatch calibration"}))
			if err != nil || len(recalled.Msg.GetHits()) == 0 || !strings.Contains(recalled.Msg.GetHits()[0].GetText(), "copper standard") {
				return fmt.Errorf("private recall with dependencies offline: %v", err)
			}
			if len(recalled.Msg.GetDegradations()) == 0 || recalled.Msg.GetDegradations()[0].GetReason() != "SEMANTIC_UNAVAILABLE" {
				return fmt.Errorf("recall omitted lexical degradation while its inference peer was unavailable")
			}
			if recalled.Header().Get("X-Source-Ledger-Policy-Revision") == "" {
				return fmt.Errorf("private recall omitted its revision")
			}
			shared, err := url.Parse(publicURL)
			if err != nil {
				return err
			}
			proxy := httptest.NewServer(httputil.NewSingleHostReverseProxy(shared))
			defer proxy.Close()
			throughProxy := recall.NewRecallServiceClient(proxy.Client(), proxy.URL)
			forged := connect.NewRequest(&recallv1.RecallRequest{Query: "nuthatch calibration"})
			forged.Header().Set("X-Vrooli-Local-HTTP-Role", "owner")
			forged.Header().Set("X-Forwarded-For", "127.0.0.1")
			resp, err := throughProxy.Recall(ctx, forged)
			if connect.CodeOf(err) != connect.CodeUnavailable || resp != nil {
				return fmt.Errorf("shared proxy must fail closed during identity outage, got %v", err)
			}
			return nil
		},
	})
}

func TestE2E_SignedWorkspaceMemberCannotLookupAnotherCorpus(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("OS-private owner transport unavailable")
	}
	variant := fmt.Sprintf("workspace-test-%d", os.Getpid())
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"keys":[{"kid":"workspace-fixture","kty":"RSA","alg":"RS256","n":%q,"e":"AQAB"}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()))
	}))
	defer jwks.Close()
	boottest.Run(t, boottest.Config{
		Service: "source-ledger-api",
		Variant: variant,
		Env: []string{
			"VROOLI_RESEARCH_HOME=" + t.TempDir(),
			"VROOLI_VARIANT_DEPENDENCIES=search-hub,ai-gateway",
			"VROOLI_MEMORY_TEAM_ACCESS=true",
			"VROOLI_AUTH_PROVIDERS=scenario_authenticator",
			"VROOLI_AUTH_SCENARIO_AUDIENCE=scenario-authenticator:source-ledger",
			"VROOLI_AUTH_SCENARIO_JWKS_URL=" + jwks.URL,
		},
		AfterHealthy: func(ctx context.Context, sharedURL string) error {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			privateClient := &http.Client{
				Transport: localhttp.NewTransport(cliutil.InstanceSlug("source-ledger", variant), false),
				Timeout:   5 * time.Second,
			}
			admin := scopes.NewScopesServiceClient(privateClient, localhttp.BaseURL)
			expires := timestamppb.New(time.Now().Add(time.Hour))
			for scope, owner := range map[string]string{"team:one": "alice", "team:two": "bob"} {
				_, err := admin.CreateScope(ctx, connect.NewRequest(&scopesv1.CreateScopeRequest{Scope: &scopesv1.Scope{
					Id: scope, Label: scope, FrontierTarget: 5, WakeBudget: 20, MaxEntryLines: 2,
				}}))
				require.NoError(t, err)
				_, err = admin.ReplaceCorpusAccess(ctx, connect.NewRequest(&scopesv1.ReplaceCorpusAccessRequest{
					Scope: scope, Reason: "synthetic workspace boundary test",
					Policy: &scopesv1.CorpusAccessPolicy{Mode: "team", Tenant: scope, Owner: owner,
						OwnerProvider: "scenario_authenticator", OwnerIssuer: "scenario-authenticator", ValidUntil: expires},
				}))
				require.NoError(t, err)
			}
			journalClient := journal.NewJournalServiceClient(http.DefaultClient, sharedURL)
			alice := workspaceToken(t, key, "alice")
			bob := workspaceToken(t, key, "bob")
			appendReq := workspaceRequest(&journalv1.AppendEntryRequest{Scope: "team:one", Body: "first workspace evidence"}, alice)
			appended, err := journalClient.AppendEntry(ctx, appendReq)
			require.NoError(t, err)
			id := appended.Msg.GetEntry().GetId()
			require.NotEmpty(t, id)

			entry, err := journalClient.GetEntry(ctx, workspaceRequest(&journalv1.GetEntryRequest{Scope: "team:one", Id: id}, alice))
			require.NoError(t, err)
			require.Equal(t, "first workspace evidence", entry.Msg.GetEntry().GetBody())

			for _, scope := range []string{"team:one", "unknown-scope"} {
				response, err := journalClient.GetEntry(ctx, workspaceRequest(&journalv1.GetEntryRequest{Scope: scope, Id: id}, bob))
				require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
				require.Nil(t, response)
			}
			response, err := journalClient.GetEntry(ctx, workspaceRequest(&journalv1.GetEntryRequest{Scope: "team:two", Id: id}, bob))
			require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
			require.Nil(t, response)

			sharedScopes := scopes.NewScopesServiceClient(http.DefaultClient, sharedURL)
			visible, err := sharedScopes.ListScopes(ctx, workspaceRequest(&scopesv1.ListScopesRequest{}, bob))
			require.NoError(t, err)
			require.Len(t, visible.Msg.GetScopes(), 1)
			require.Equal(t, "team:two", visible.Msg.GetScopes()[0].GetId())

			_, err = admin.ReplaceCorpusAccess(ctx, connect.NewRequest(&scopesv1.ReplaceCorpusAccessRequest{
				Scope: "team:one", Reason: "transfer corpus administration", ExpectedRevision: 1,
				Policy: &scopesv1.CorpusAccessPolicy{Mode: "team", Tenant: "team:one", Owner: "carol",
					OwnerProvider: "scenario_authenticator", OwnerIssuer: "scenario-authenticator", ValidUntil: expires},
			}))
			require.NoError(t, err)
			stale := workspaceRequest(&scopesv1.GetPolicyRequest{Scope: "team:one"}, alice)
			stale.Header().Set("X-Source-Ledger-Expected-Revision", entry.Header().Get("X-Source-Ledger-Policy-Revision"))
			stale.Header().Set("X-Source-Ledger-Expected-Operation", journal.JournalServiceGetEntryProcedure)
			policy, err := sharedScopes.GetPolicy(ctx, stale)
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			require.Nil(t, policy)
			return nil
		},
	})
}

func workspaceRequest[T any](msg *T, token string) *connect.Request[T] {
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", "Bearer "+token)
	return req
}

func workspaceToken(t *testing.T, key *rsa.PrivateKey, subject string) string {
	t.Helper()
	claims, err := json.Marshal(map[string]any{
		"sub": subject, "iss": "scenario-authenticator", "aud": "scenario-authenticator:source-ledger",
		"exp": time.Now().Add(time.Hour).Unix(), "scope": []string{"source-ledger:read", "source-ledger:write"},
	})
	require.NoError(t, err)
	enc := base64.RawURLEncoding.EncodeToString
	encoded := enc([]byte(`{"alg":"RS256","kid":"workspace-fixture","typ":"JWT"}`)) + "." + enc(claims)
	digest := sha256.Sum256([]byte(encoded))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return encoded + "." + enc(signature)
}

func TestE2E_DefaultTCPPersonalAccess(t *testing.T) {
	boottest.Run(t, boottest.Config{
		Service: "source-ledger-api", Variant: fmt.Sprintf("open-test-%d", os.Getpid()),
		Env: []string{"VROOLI_RESEARCH_HOME=" + t.TempDir(), "VROOLI_MEMORY_TEAM_ACCESS=", "VROOLI_VARIANT_DEPENDENCIES=search-hub,ai-gateway"},
		AfterHealthy: func(ctx context.Context, publicURL string) error {
			j := journal.NewJournalServiceClient(http.DefaultClient, publicURL)
			appended, err := j.AppendEntry(ctx, connect.NewRequest(&journalv1.AppendEntryRequest{Body: "Anonymous TCP personal memory evidence."}))
			if err != nil || appended.Msg.GetEntry().GetId() == "" {
				return fmt.Errorf("TCP append: %v", err)
			}
			r := recall.NewRecallServiceClient(http.DefaultClient, publicURL)
			result, err := r.Recall(ctx, connect.NewRequest(&recallv1.RecallRequest{Query: "Anonymous TCP personal memory evidence"}))
			if err != nil || len(result.Msg.GetHits()) == 0 {
				return fmt.Errorf("TCP recall: %v", err)
			}
			return nil
		},
	})
}
