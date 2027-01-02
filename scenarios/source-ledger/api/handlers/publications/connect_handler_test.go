package publications

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	publicationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications"
	publicationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications/publications_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
	_ "modernc.org/sqlite"

	"source-ledger/internal/access"
	"source-ledger/internal/forest"
	"source-ledger/internal/journal"
	"source-ledger/internal/policy"
	"source-ledger/internal/publications"
	"source-ledger/internal/server"
	"source-ledger/internal/sourcepolicy"
)

func TestPublicationRecipientAndWithdrawal(t *testing.T) {
	ctx := t.Context()
	db, client := publicationFixture(t)
	trust := sourcepolicy.NewRepository(db.Primary())
	source := sourcepolicy.Reference{
		SourceID: "publisher:original", Author: "Original author", ArtifactURI: "https://example.invalid/research",
		ArtifactVersion: "one", EvidenceChainID: "report-chain",
	}
	const body = "The supplier has posted a versioned certificate."
	appendEntry(t, db, "team:publisher", journal.Entry{ID: "selected", Body: body, Source: source, Import: journal.ImportProvenance{Path: "/private/original"}})
	appendEntry(t, db, "team:publisher", journal.Entry{ID: "private", Body: "Private material which was never selected."})
	_, _, err := trust.Set(ctx, "team:publisher", sourcepolicy.Decision{
		Target: sourcepolicy.Target{Kind: "entry", ID: "selected"},
		State:  sharedv1.TrustState_TRUST_STATE_ACCEPTED, Reviewer: "alice", Reason: "Review certificate",
	}, 0)
	require.NoError(t, err)

	publish := &publicationsv1.PublishRequest{
		Scope: "team:publisher", EntryId: "selected", ExpectedBodySha256: bodyDigest(body),
		RequestKey: "publish-selected", RightsBasis: "Publisher owns redistribution rights",
		ReuseTerms: "Recipient may retain and reference the selected body", IncludeSourceReference: true,
	}
	for _, actor := range []string{"", "browser", "recipient", "manage-only", "write-only", "agent"} {
		_, err := client.Publish(ctx, withActor(actor, publish))
		require.Error(t, err, "publish by %q", actor)
	}
	publish.ExpectedBodySha256 = bodyDigest("stale selection")
	_, err = client.Publish(ctx, withActor("publisher", publish))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	publish.ExpectedBodySha256 = bodyDigest(body)
	published, err := client.Publish(ctx, withActor("publisher", publish))
	require.NoError(t, err)
	id := published.Msg.GetReceipt().GetPublicationId()
	require.True(t, publications.ValidID(id))
	replayed, err := client.Publish(ctx, withActor("publisher", publish))
	require.NoError(t, err)
	require.Equal(t, published.Msg.GetReceipt().GetPublicationId(), replayed.Msg.GetReceipt().GetPublicationId())
	terms := publish.ReuseTerms
	publish.ReuseTerms = "Different terms cannot reuse the same operation key"
	_, err = client.Publish(ctx, withActor("publisher", publish))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	publish.ReuseTerms = terms

	get := &publicationsv1.GetCurrentRequest{PublicationId: id}
	for _, actor := range []string{"", "browser", "agent"} {
		_, err := client.GetCurrent(ctx, withActor(actor, get))
		require.Error(t, err, "read publication by %q", actor)
	}
	current, err := client.GetCurrent(ctx, withActor("recipient", get))
	require.NoError(t, err)
	require.Equal(t, "no-store", current.Header().Get("Cache-Control"))
	require.Equal(t, body, current.Msg.GetArtifact().GetBody())
	require.Equal(t, bodyDigest(body), current.Msg.GetArtifact().GetBodySha256())
	require.Equal(t, source.ArtifactURI, current.Msg.GetArtifact().GetSource().GetArtifactUri())
	require.Equal(t, source.Author, current.Msg.GetArtifact().GetSource().GetAuthor())
	require.Equal(t, publish.GetReuseTerms(), current.Msg.GetArtifact().GetReuseTerms())
	require.Equal(t, publish.GetRightsBasis(), current.Msg.GetArtifact().GetRightsBasis())
	require.NotEmpty(t, current.Msg.GetArtifact().GetPublisher().GetPrincipalId())
	require.Empty(t, current.Msg.GetArtifact().GetPublisher().GetSubject())
	delegated := withActor("publication-agent", get)
	delegated.Header().Set("X-Fixture-Grant", "source-ledger:publication/"+id)
	agentResult, err := client.GetCurrent(ctx, delegated)
	require.NoError(t, err)
	require.Equal(t, body, agentResult.Msg.GetArtifact().GetBody())
	wrongTarget := withActor("publication-agent", get)
	wrongTarget.Header().Set("X-Fixture-Grant", "source-ledger:publication/a-different-artifact")
	_, err = client.GetCurrent(ctx, wrongTarget)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = client.GetCurrent(ctx, withActor("isolated", get))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))

	// Receiving the artifact does not import a trust assertion. The recipient
	// independently records evidence and applies a different policy to it.
	imported := appendEntry(t, db, "team:recipient", journal.Entry{
		ID: "received-copy", Body: current.Msg.GetArtifact().GetBody(),
		Source: sourcepolicy.ReferenceFromProto(current.Msg.GetArtifact().GetSource()),
	})
	crossScope := &publicationsv1.PublishRequest{
		Scope: "team:publisher", EntryId: imported.ID, ExpectedBodySha256: bodyDigest(body), RequestKey: "wrong-corpus",
		RightsBasis: publish.GetRightsBasis(), ReuseTerms: publish.GetReuseTerms(),
	}
	_, err = client.Publish(ctx, withActor("publisher", crossScope))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	entryReader := journal.NewSQLiteRepository(db.Primary())
	received, err := entryReader.Get(policy.WithScope(ctx, "team:recipient"), imported.ID)
	require.NoError(t, err)
	require.Equal(t, sharedv1.TrustState_TRUST_STATE_UNREVIEWED, received.Trust)
	_, _, err = trust.Set(ctx, "team:recipient", sourcepolicy.Decision{
		Target: sourcepolicy.Target{Kind: "chain", ID: source.EvidenceChainID},
		State:  sharedv1.TrustState_TRUST_STATE_QUARANTINED, Reviewer: "bob", Reason: "Receiver assessment",
	}, 0)
	require.NoError(t, err)
	_, err = journal.NewPublicationReader(db.Reader()).Get(policy.WithScope(ctx, "team:recipient"), imported.ID, 4096)
	require.Error(t, err)
	stillPublished, err := client.GetCurrent(ctx, withActor("recipient", get))
	require.NoError(t, err)
	require.Equal(t, body, stillPublished.Msg.GetArtifact().GetBody())

	_, _, err = trust.Set(ctx, "team:publisher", sourcepolicy.Decision{
		Target: sourcepolicy.Target{Kind: "entry", ID: "selected"},
		State:  sharedv1.TrustState_TRUST_STATE_QUARANTINED, Reviewer: "alice", Reason: "New certificate withdrawn",
	}, 1)
	require.NoError(t, err)
	ineligible, err := client.GetCurrent(ctx, withActor("recipient", get))
	require.NoError(t, err)
	require.Equal(t, publicationsv1.PublicationState_PUBLICATION_STATE_UNAVAILABLE, ineligible.Msg.GetReceipt().GetState())
	require.Nil(t, ineligible.Msg.GetArtifact())

	const updated = "The supplier now provides a different certificate."
	appendEntry(t, db, "team:publisher", journal.Entry{ID: "replacement", Body: updated, Source: source})
	publish.PublicationId, publish.ExpectedRevision = id, 1
	publish.EntryId, publish.ExpectedBodySha256, publish.RequestKey = "replacement", bodyDigest(updated), "publish-replacement"
	publish.IncludeSourceReference = false
	second, err := client.Publish(ctx, withActor("publisher", publish))
	require.NoError(t, err)
	require.EqualValues(t, 2, second.Msg.GetReceipt().GetArtifactVersion())
	current, err = client.GetCurrent(ctx, withActor("recipient", get))
	require.NoError(t, err)
	require.Equal(t, updated, current.Msg.GetArtifact().GetBody())
	require.Nil(t, current.Msg.GetArtifact().GetSource())

	releaseCheck := publications.NewService(publications.NewSQLiteRepository(db), journal.NewPublicationReader(db.Reader()), time.Now)
	beforeWithdrawal, err := releaseCheck.Current(ctx, id)
	require.NoError(t, err)

	withdraw := &publicationsv1.WithdrawRequest{
		Scope: "team:publisher", PublicationId: id, Reason: "Private incident reference", RequestKey: "withdraw-selected", ExpectedRevision: 2,
	}
	_, err = client.Withdraw(ctx, withActor("recipient", withdraw))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	withdrawn, err := client.Withdraw(ctx, withActor("publisher", withdraw))
	require.NoError(t, err)
	require.EqualValues(t, 3, withdrawn.Msg.GetReceipt().GetRevision())
	require.ErrorIs(t, releaseCheck.ConfirmCurrent(ctx, beforeWithdrawal.Receipt), publications.ErrConflict)
	replayWithdrawal, err := client.Withdraw(ctx, withActor("publisher", withdraw))
	require.NoError(t, err)
	require.EqualValues(t, 3, replayWithdrawal.Msg.GetReceipt().GetRevision())
	current, err = client.GetCurrent(ctx, withActor("recipient", get))
	require.NoError(t, err)
	require.Equal(t, publicationsv1.PublicationState_PUBLICATION_STATE_WITHDRAWN, current.Msg.GetReceipt().GetState())
	require.EqualValues(t, 2, current.Msg.GetReceipt().GetArtifactVersion())
	require.Nil(t, current.Msg.GetArtifact())
	publish.ExpectedRevision, publish.RequestKey = 3, "publish-after-withdrawal"
	_, err = client.Publish(ctx, withActor("publisher", publish))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	var count int
	require.NoError(t, db.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM publication_events WHERE publication_id=?", id).Scan(&count))
	require.Equal(t, 3, count)
	var accessRevision, trustRevision int64
	require.NoError(t, db.Reader().QueryRowContext(ctx, `SELECT access_revision, admitted_trust_revision
FROM publication_events WHERE publication_id=? AND revision=1`, id).Scan(&accessRevision, &trustRevision))
	require.EqualValues(t, 1, accessRevision)
	require.EqualValues(t, 1, trustRevision)
	require.NoError(t, db.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM publication_artifacts WHERE publication_id=?", id).Scan(&count))
	require.Equal(t, 2, count)
}

func TestConcurrentPublicationReplacementUsesOneRevision(t *testing.T) {
	ctx := t.Context()
	db, client := publicationFixture(t)
	for _, body := range []string{"initial", "first", "second"} {
		appendEntry(t, db, "team:publisher", journal.Entry{ID: body, Body: body})
	}
	publish := func(id, body string, previous int64) (*publicationsv1.PublicationReceipt, error) {
		req := &publicationsv1.PublishRequest{
			Scope: "team:publisher", PublicationId: id, ExpectedRevision: previous,
			EntryId: body, ExpectedBodySha256: bodyDigest(body), RequestKey: "publish-" + body,
			RightsBasis: "All content in the fixture belongs to the publisher", ReuseTerms: "Recipients may quote with attribution",
		}
		response, err := client.Publish(ctx, withActor("publisher", req))
		if err != nil {
			return nil, err
		}
		return response.Msg.GetReceipt(), nil
	}
	created, err := publish("", "initial", 0)
	require.NoError(t, err)
	id := created.GetPublicationId()
	outcomes := make(chan error, 2)
	for _, body := range []string{"first", "second"} {
		go func() {
			_, err := publish(id, body, 1)
			outcomes <- err
		}()
	}
	codes := []connect.Code{connect.CodeOf(<-outcomes), connect.CodeOf(<-outcomes)}
	require.ElementsMatch(t, []connect.Code{connect.CodeOf(nil), connect.CodeAborted}, codes)
	result, err := client.GetCurrent(ctx, withActor("recipient", &publicationsv1.GetCurrentRequest{PublicationId: id}))
	require.NoError(t, err)
	require.EqualValues(t, 2, result.Msg.GetReceipt().GetArtifactVersion())
	require.Contains(t, []string{"first", "second"}, result.Msg.GetArtifact().GetBody())
}

func publicationFixture(t *testing.T) (*database.RoutedDB, publicationsconnect.PublicationsServiceClient) {
	t.Helper()
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	ctx := t.Context()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "source-ledger.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, ddl := range []string{
		journal.Schema(), forest.Schema(), access.Schema(), publications.Schema(),
		`CREATE TABLE scopes(id TEXT PRIMARY KEY); INSERT INTO scopes VALUES ('team:publisher'), ('team:recipient');`,
	} {
		_, err := db.Primary().ExecContext(ctx, ddl)
		require.NoError(t, err)
	}
	now := time.Now
	accessService := access.NewService(access.NewSQLiteRepository(db.Primary(), db.Reader()), now)
	humanGrant := func(subject string, permissions ...access.Permission) access.Grant {
		return access.Grant{
			Subject: subject, Provider: string(identity.SourceScenarioAuthenticator), Kind: string(identity.ActorHuman),
			Issuer: "fixture-issuer", Permissions: permissions,
		}
	}
	for _, corpus := range []struct {
		scope, owner string
		grants       []access.Grant
	}{
		{"team:publisher", "alice", []access.Grant{humanGrant("mallory", access.Manage), humanGrant("write-only", access.Read, access.Manage)}},
		{"team:recipient", "bob", nil},
	} {
		_, err := accessService.Replace(ctx, corpus.scope, access.Policy{
			Tenant: corpus.scope, Owner: corpus.owner, OwnerIssuer: "fixture-issuer", OwnerProvider: string(identity.SourceScenarioAuthenticator),
			Mode: access.Team, ValidUntil: now().Add(time.Hour), Grants: corpus.grants,
		}, 0, access.LocalOwner, "Fixture corpus")
		require.NoError(t, err)
	}
	gate := (&access.Gate{
		Service: accessService, IsPrivate: func(ctx context.Context) bool { return ctx.Value(ownerKey{}) == true },
		IsPersonalBrowser: func(ctx context.Context) bool { return ctx.Value(browserKey{}) == true },
		TrustRevision: func(ctx context.Context, scope string) (int64, error) {
			return sourcepolicy.Revision(ctx, db.Reader(), scope)
		},
	}).Middleware(server.New(server.Deps{Clock: schedule.System()}, Module(db, nil)).Handler())
	handler := devrouting.NewService(db, filerouting.New(storage.Paths{})).PinnedTestModeMiddleware(gate)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		switch r.Header.Get("Authorization") {
		case "Bearer publisher":
			ctx = identity.WithPrincipal(ctx, fixtureHuman("alice", "source-ledger:read", "source-ledger:write", "source-ledger:destructive"))
		case "Bearer recipient":
			ctx = identity.WithPrincipal(ctx, fixtureHuman("bob", "source-ledger:read"))
		case "Bearer manage-only":
			ctx = identity.WithPrincipal(ctx, fixtureHuman("mallory", "source-ledger:read", "source-ledger:write", "source-ledger:destructive"))
		case "Bearer write-only":
			ctx = identity.WithPrincipal(ctx, fixtureHuman("write-only", "source-ledger:read", "source-ledger:write"))
		case "Bearer browser":
			ctx = context.WithValue(ctx, browserKey{}, true)
		case "Bearer publication-agent":
			ctx = identity.WithPrincipal(ctx, identity.Principal{
				Verified: true, Kind: identity.ActorAgent, Subject: "delegated-recipient",
				Source: identity.SourceAgentProvenance, Scopes: []string{"source-ledger:read"},
				Grant: &identity.OperationGrant{
					ID: "publication-read", Approver: "bob", ExpiresAt: time.Now().Add(time.Hour),
					Operations: []string{"ledger.read_publication"},
					Targets:    []string{r.Header.Get("X-Fixture-Grant")},
				},
			})
		case "Bearer isolated":
			ctx = context.WithValue(ctx, ownerKey{}, true)
			r.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
		case "Bearer agent":
			ctx = identity.WithPrincipal(ctx, identity.Principal{
				Verified: true, Kind: identity.ActorAgent, Subject: "recipient-run", Source: identity.SourceAgentProvenance,
				Scopes: []string{"source-ledger:read"},
			})
		}
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)
	return db, publicationsconnect.NewPublicationsServiceClient(srv.Client(), srv.URL)
}

type browserKey struct{}
type ownerKey struct{}

func fixtureHuman(subject string, scopes ...string) identity.Principal {
	return identity.Principal{
		Verified: true, Subject: subject, Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator,
		Issuer: "fixture-issuer", Scopes: scopes, ExpiresAt: time.Now().Add(time.Hour),
	}
}

func appendEntry(t *testing.T, db *database.RoutedDB, scope string, entry journal.Entry) journal.Entry {
	t.Helper()
	entry.Scope, entry.Kind, entry.FacetID, entry.CreatedAt = scope, "observation", journal.UnclassifiedFacet, time.Now().UTC()
	created, err := journal.NewSQLiteRepository(db.Primary()).Append(policy.WithScope(t.Context(), scope), entry, nil)
	require.NoError(t, err)
	return created
}

func bodyDigest(body string) string {
	digest := sha256.Sum256([]byte(body))
	return hex.EncodeToString(digest[:])
}

func withActor[T any](actor string, msg *T) *connect.Request[T] {
	request := connect.NewRequest(msg)
	if actor != "" {
		request.Header().Set("Authorization", "Bearer "+actor)
	}
	return request
}
