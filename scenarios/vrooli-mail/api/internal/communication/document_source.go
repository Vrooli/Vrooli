package communication

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	contentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess"
	contentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess/contentaccess_v1connect"
)

// DocumentSource forwards only a verified Agent Manager identity to the local
// document owner. Document Manager independently checks the capability and
// exact object grant; an account grant cannot authorize a file.
type DocumentSource struct {
	Resolve    func(context.Context) (string, error)
	HTTPClient *http.Client
}

func (s DocumentSource) ReadReviewFile(ctx context.Context, scope ProposalScope, ref string) (ReviewSource, error) {
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok || !p.IsVerified() || p.Kind != identity.ActorAgent || p.Source != identity.SourceAgentProvenance || p.OwnerSubject() != scope.OwnerSubject || provenance.ForwardedIdentityToken(ctx) == "" || !scope.valid() || !packetName(ref) {
		return ReviewSource{}, ErrDecisionFilesUnavailable
	}
	resolve := s.Resolve
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "document-manager")
		}
	}
	base, err := resolve(ctx)
	if err != nil {
		return ReviewSource{}, ErrDecisionFilesUnavailable
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ReviewSource{}, ErrDecisionFilesUnavailable
	}
	probe := &http.Request{URL: u}
	if !cliutil.TrustedIdentityDestination(probe) {
		return ReviewSource{}, ErrDecisionFilesUnavailable
	}
	client := s.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	client = apihttp.NewTestModeClient(client)
	api := contentconnect.NewContentAccessServiceClient(client, strings.TrimRight(u.String(), "/"), connect.WithReadMaxBytes(90<<20))
	resp, err := api.ReadOriginal(ctx, connect.NewRequest(&contentv1.ReadOriginalRequest{DocumentId: ref}))
	if err != nil || resp == nil || resp.Msg == nil || resp.Msg.DocumentId != ref || len(resp.Msg.Content) > int(maxHubBlobBytes) || !validSHA256(resp.Msg.ContentSha256) || resp.Msg.MediaType == "" {
		return ReviewSource{}, ErrDecisionFilesUnavailable
	}
	digest := sha256.Sum256(resp.Msg.Content)
	if hex.EncodeToString(digest[:]) != resp.Msg.ContentSha256 {
		return ReviewSource{}, ErrDecisionFilesUnavailable
	}
	return ReviewSource{Content: resp.Msg.Content, MediaType: resp.Msg.MediaType, Version: resp.Msg.ContentSha256 + "|" + resp.Msg.MediaType}, nil
}
func (s DocumentSource) RecheckReviewFile(ctx context.Context, scope ProposalScope, ref, version string) error {
	current, err := s.ReadReviewFile(ctx, scope, ref)
	if err != nil || current.Version != version {
		return errors.New("document access or revision changed")
	}
	return nil
}
