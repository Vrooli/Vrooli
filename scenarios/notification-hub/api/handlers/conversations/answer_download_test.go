package conversations_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	conversationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations/conversations_v1connect"
	conversationsH "notification-hub/handlers/conversations"
	"notification-hub/internal/hub"
	"notification-hub/internal/modules"
	"notification-hub/internal/testutil/hubtest"
)

func TestRequesterDownloadsAnswerFilesAndImages(t *testing.T) {
	ctx := context.Background()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	service.SetDefaultRecipient("alice")
	service.SetAttachmentStore(hub.StaticBlobStore(blobstore.NewFilesystemBlobStore(t.TempDir())))
	router := mux.NewRouter()
	conversationsH.Module(service).Mount(router)
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		if token != "sender" && token != "other" {
			return &cliutil.VerifyResult{Valid: false}, nil
		}
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: token, Subject: "alice"}}, nil
	})
	server := httptest.NewServer(provenance.Middleware(verifier)(router))
	defer server.Close()
	client := conversationsconnect.NewConversationsServiceClient(server.Client(), server.URL)
	owner := conversationsconnect.NewConversationsServiceClient(server.Client(), server.URL, asSubject("alice"))
	asked, err := client.Ask(ctx, agentAsk("sender", "response-download"))
	require.NoError(t, err)
	image := []byte{0x89, 'P', 'N', 'G', 13, 10, 26, 10, 0, 0, 0, 0}
	document := []byte("response evidence")
	imageHash, documentHash := fmt.Sprintf("%x", sha256.Sum256(image)), fmt.Sprintf("%x", sha256.Sum256(document))
	for _, blob := range []struct {
		hash, media string
		data        []byte
	}{{imageHash, "image/png", image}, {documentHash, "text/plain", document}} {
		_, err = client.PutAttachmentBlob(ctx, connect.NewRequest(&v1.PutAttachmentBlobRequest{Sha256: blob.hash, MediaType: blob.media, Content: blob.data}))
		require.NoError(t, err)
	}
	_, err = owner.Answer(ctx, connect.NewRequest(&v1.AnswerRequest{AskId: asked.Msg.GetAskId(), Answer: "yes", Images: []*v1.AnswerImage{{Name: "plot.png", Sha256: imageHash, MediaType: "image/png", SizeBytes: int64(len(image))}}, Attachments: []*v1.AnswerAttachment{{Name: "report.txt", Sha256: documentHash, MediaType: "text/plain", SizeBytes: int64(len(document))}}}))
	require.NoError(t, err)
	for _, file := range []struct {
		path string
		data []byte
	}{{"answer-images/plot.png", image}, {"answer-files/report.txt", document}} {
		for _, reader := range []struct {
			token  string
			status int
		}{{"sender", http.StatusOK}, {"other", http.StatusNotFound}} {
			req, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/asks/"+asked.Msg.GetAskId()+"/"+file.path, nil)
			require.NoError(t, err)
			req.Header.Set(cliutil.HeaderAgentIdentityToken, reader.token)
			resp, err := server.Client().Do(req)
			require.NoError(t, err)
			data, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			require.Equal(t, reader.status, resp.StatusCode)
			if reader.status == http.StatusOK {
				require.Equal(t, file.data, data)
			}
		}
	}
}

func TestPortfolioStewardDownloadsAnswerFilesAndImagesOnlyWhileAskIsAttested(t *testing.T) {
	f := newReaderFixture(t)
	ctx := context.Background()
	owner := conversationsconnect.NewConversationsServiceClient(http.DefaultClient, f.url, asSubject("alice"))
	image := []byte{0x89, 'P', 'N', 'G', 13, 10, 26, 10, 0, 0, 0, 0}
	document := []byte("legacy decision evidence")
	imageHash, documentHash := fmt.Sprintf("%x", sha256.Sum256(image)), fmt.Sprintf("%x", sha256.Sum256(document))
	for _, blob := range []struct {
		hash, media string
		data        []byte
	}{{imageHash, "image/png", image}, {documentHash, "text/plain", document}} {
		_, err := owner.PutAttachmentBlob(ctx, connect.NewRequest(&v1.PutAttachmentBlobRequest{Sha256: blob.hash, MediaType: blob.media, Content: blob.data}))
		require.NoError(t, err)
	}
	key := "portfolio-steward:roadmap:2026-11-16"
	askID := f.ask(t, "run:valid-run-1+s=alice", key, func(req *v1.AskRequest) { req.SubjectKey = key })
	paths := []struct {
		path string
		data []byte
	}{
		{"answer-images/plot.png", image},
		{"answer-files/report.txt", document},
	}
	read := func(path string) *http.Response {
		req, err := http.NewRequest(http.MethodGet, f.url+"/api/v1/asks/"+url.PathEscape(askID)+"/"+path, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer snd-steward")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		return resp
	}
	for _, item := range paths {
		response := read(item.path)
		require.Equal(t, http.StatusNotFound, response.StatusCode, "a legacy ask without its exact continuity attestation is hidden")
		_ = response.Body.Close()
	}

	attestPortfolioAsk(t, f, "run:valid-run-1+s=alice", askID)
	_, err := owner.Answer(ctx, connect.NewRequest(&v1.AnswerRequest{
		AskId: askID, Answer: "yes",
		Images:      []*v1.AnswerImage{{Name: "plot.png", Sha256: imageHash, MediaType: "image/png", SizeBytes: int64(len(image))}},
		Attachments: []*v1.AnswerAttachment{{Name: "report.txt", Sha256: documentHash, MediaType: "text/plain", SizeBytes: int64(len(document))}},
	}))
	require.NoError(t, err)
	for _, item := range paths {
		response := read(item.path)
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode)
		require.Equal(t, item.data, body)
	}

	_, err = f.primary.ExecContext(ctx, `DELETE FROM ask_source_attestations WHERE ask_id=? AND source='portfolio-steward' AND recipient='alice'`, askID)
	require.NoError(t, err)
	for _, item := range paths {
		response := read(item.path)
		require.Equal(t, http.StatusNotFound, response.StatusCode, "revoking the exact continuity attestation hides answer content")
		_ = response.Body.Close()
	}
}
