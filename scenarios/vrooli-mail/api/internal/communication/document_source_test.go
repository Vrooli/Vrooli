package communication

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	contentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess"
	contentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess/contentaccess_v1connect"
)

type documentVerifier struct{}

func (documentVerifier) Verify(token string) (*cliutil.VerifyResult, error) {
	return &cliutil.VerifyResult{Valid: token == "fixture-agent", Claims: &cliutil.VerifiedClaims{RunID: "run", Subject: "owner", Scopes: []string{"document-manager:read"}, ExpiresAt: time.Now().Add(time.Hour).Unix()}}, nil
}

type documentHandler struct {
	contentconnect.UnimplementedContentAccessServiceHandler
	t            *testing.T
	seen         *int
	content      []byte
	hash         string
	testModeSeen *bool
}

func (h documentHandler) ReadOriginal(_ context.Context, req *connect.Request[contentv1.ReadOriginalRequest]) (*connect.Response[contentv1.ReadOriginalResponse], error) {
	*h.seen++
	if req.Header().Get(apihttp.TestModeHeader) == apihttp.TestModeValue {
		*h.testModeSeen = true
	}
	if req.Header().Get(cliutil.HeaderAgentIdentityToken) != "fixture-agent" {
		h.t.Error("identity not forwarded")
	}
	return connect.NewResponse(&contentv1.ReadOriginalResponse{DocumentId: "doc", ContentSha256: h.hash, MediaType: "text/plain", Content: h.content}), nil
}

func TestDocumentSourceForwardsOnlyVerifiedAgentAndChecksBytes(t *testing.T) {
	content := []byte("synthetic evidence")
	digest := sha256.Sum256(content)
	hash := hex.EncodeToString(digest[:])
	seen := 0
	testModeSeen := false
	_, docHandler := contentconnect.NewContentAccessServiceHandler(documentHandler{t: t, seen: &seen, content: content, hash: hash, testModeSeen: &testModeSeen})
	doc := httptest.NewServer(docHandler)
	defer doc.Close()
	source := DocumentSource{Resolve: func(context.Context) (string, error) { return doc.URL, nil }}
	scope := ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	var read ReviewSource
	var readErr, errorAgain error
	handler := provenance.Middleware(documentVerifier{})(authn.Middleware(authn.Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := database.WithTestMode(r.Context())
		read, readErr = source.ReadReviewFile(ctx, scope, "doc")
		errorAgain = source.RecheckReviewFile(ctx, scope, "doc", read.Version)
	})))
	req := httptest.NewRequest("POST", "http://localhost/review", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "fixture-agent")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if readErr != nil || errorAgain != nil || string(read.Content) != string(content) || seen != 2 || !testModeSeen {
		t.Fatalf("read=%+v err=%v recheck=%v calls=%d testMode=%t", read, readErr, errorAgain, seen, testModeSeen)
	}
	req = httptest.NewRequest("POST", "http://localhost/review", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "invalid")
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if readErr == nil || seen != 2 {
		t.Fatalf("invalid identity reached source: %v calls=%d", readErr, seen)
	}
}
