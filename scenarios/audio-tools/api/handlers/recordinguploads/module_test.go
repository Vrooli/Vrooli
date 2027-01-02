package recordinguploads

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	uploads "audio-tools/internal/recordinguploads"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	_ "modernc.org/sqlite"
)

func TestRecordingUploadConnectTransport(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{
		Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "upload.db"), MaxOpenConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(uploads.Schema)))
	repo, err := uploads.NewSQLite(db, make([]byte, 32))
	require.NoError(t, err)
	service := uploads.New(repo, schedule.System())
	router := mux.NewRouter()
	Module(service).Mount(router)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := r.Header.Get("X-Fixture-Issuer")
		if issuer != "" {
			// Replace the verified identity boundary, as in RecordingJobs'
			// integration test. A header alone creates no principal in the module.
			p := identity.Principal{Kind: identity.ActorHuman, Verified: issuer != "unverified",
				Source: identity.SourceScenarioAuthenticator, Issuer: issuer, Realm: "audio", Subject: "shared-subject"}
			if issuer == "agent" {
				p.Kind = identity.ActorAgent
			}
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
			if issuer == "leased-test" {
				r = r.WithContext(database.WithTestMode(r.Context()))
			}
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(host.Close)
	client := sttconnect.NewRecordingUploadsServiceClient(host.Client(), host.URL, connect.WithProtoJSON())

	data := bytes.Repeat([]byte("a"), uploads.ChunkBytes)
	tail := bytes.Repeat([]byte("b"), 2<<20+17)
	h := sha256.New()
	for _, chunk := range [][]byte{data, data, tail} {
		_, err := h.Write(chunk)
		require.NoError(t, err)
	}
	digest := h.Sum(nil)
	begin := &sttv1.BeginRecordingUploadRequest{RequestKey: uuid.NewString(), TotalBytes: int64(2*len(data) + len(tail)), Sha256: digest}
	for _, issuer := range []string{"", "unverified", "agent"} {
		_, err := client.BeginRecordingUpload(ctx, request(issuer, begin))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	}
	_, err = client.BeginRecordingUpload(ctx, request("leased-test", begin))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = client.BeginRecordingUpload(ctx, request("bank", &sttv1.BeginRecordingUploadRequest{
		RequestKey: uuid.NewString(), TotalBytes: uploads.MaxBytes + 1, Sha256: digest,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	response, err := client.BeginRecordingUpload(ctx, request("bank", begin))
	require.NoError(t, err)
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	require.Equal(t, digest, response.Msg.GetSha256())
	id := response.Msg.GetUploadId()
	get := &sttv1.GetRecordingUploadRequest{UploadId: id}
	_, err = client.GetRecordingUpload(ctx, request("other-issuer", get))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	oversize := make([]byte, uploads.ChunkBytes+1)
	hash := sha256.Sum256(oversize)
	_, err = client.AppendRecordingUploadChunk(ctx, request("bank", &sttv1.AppendRecordingUploadChunkRequest{
		UploadId: id, Data: oversize, Sha256: hash[:],
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = client.AppendRecordingUploadChunk(ctx, request("bank", &sttv1.AppendRecordingUploadChunkRequest{
		UploadId: id, Data: make([]byte, maxRequestBytes), Sha256: hash[:],
	}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	for i, chunk := range [][]byte{data, data, tail} {
		hash := sha256.Sum256(chunk)
		response, err = client.AppendRecordingUploadChunk(ctx, request("bank", &sttv1.AppendRecordingUploadChunkRequest{
			UploadId: id, Sequence: int32(i), Data: chunk, Sha256: hash[:],
		}))
		require.NoError(t, err)
		require.EqualValues(t, i+1, response.Msg.GetNextSequence())
	}
	response, err = client.SealRecordingUpload(ctx, request("bank", &sttv1.SealRecordingUploadRequest{UploadId: id}))
	require.NoError(t, err)
	require.True(t, response.Msg.GetSealed())
	require.Equal(t, begin.TotalBytes, response.Msg.GetReceivedBytes())
	del := &sttv1.DeleteRecordingUploadRequest{UploadId: id}
	_, err = client.DeleteRecordingUpload(ctx, request("other-issuer", del))
	require.NoError(t, err)
	_, err = client.GetRecordingUpload(ctx, request("bank", get))
	require.NoError(t, err)
	_, err = client.DeleteRecordingUpload(ctx, request("bank", del))
	require.NoError(t, err)
	_, err = client.GetRecordingUpload(ctx, request("bank", get))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func request[T any](issuer string, message *T) *connect.Request[T] {
	req := connect.NewRequest(message)
	req.Header().Set("X-Fixture-Issuer", issuer)
	return req
}
