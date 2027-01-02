package presentationpackage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"landing-page-business-suite/cli/internal/support"
)

func Register(deps support.Dependencies) cliapp.CommandGroup {
	return cliapp.CommandGroup{Title: "Presentation Packages", Commands: []cliapp.Command{exportCommand(deps), verifyCommand(), importCommand(deps)}}
}

func adminPresentationClient(deps support.Dependencies) (lpbsconnect.ProductPresentationAdminServiceClient, string, error) {
	httpClient, baseURL, err := deps.AdminConnectHTTPClient()
	if err != nil {
		return nil, "", err
	}
	return lpbsconnect.NewProductPresentationAdminServiceClient(httpClient, baseURL), baseURL, nil
}

func exportCommand(deps support.Dependencies) cliapp.Command {
	op := cliapp.Action(func(op cliapp.OperationContext) (map[string]any, error) {
		variant := strings.TrimSpace(op.Flag("variant"))
		dir := strings.TrimSpace(op.Flag("out"))
		revision := strings.TrimSpace(op.Flag("revision"))
		if variant == "" || dir == "" {
			return nil, fmt.Errorf("--variant and --out are required")
		}
		httpClient, baseURL, err := deps.AdminConnectHTTPClient()
		if err != nil {
			return nil, err
		}
		client := lpbsconnect.NewProductPresentationAdminServiceClient(httpClient, baseURL)
		response, err := client.GetPresentation(context.Background(), connect.NewRequest(&lpbsv1.GetPresentationRequest{VariantSlug: variant, Revision: revision}))
		if err != nil {
			return nil, cliapp.WrapAPIError("get LPBS presentation", err, nil)
		}
		state := response.Msg.GetState()
		generation := uint64(0)
		if state != nil {
			generation = state.GetGeneration()
		}
		p, err := Build(variant, response.Msg.GetRevision(), generation, response.Msg.GetDocument())
		if err != nil {
			return nil, err
		}
		materializeReferences(context.Background(), httpClient, baseURL, &p, state)
		if err = Write(dir, &p); err != nil {
			return nil, err
		}
		return map[string]any{"package": dir, "format": p.Manifest.Format, "package_sha256": p.Manifest.PackageSHA256, "document_sha256": p.Manifest.DocumentSHA256, "portability": p.Manifest.Portability, "asset_count": len(p.Manifest.Assets), "publication_eligible": false}, nil
	}, func(cliapp.OperationContext, map[string]any) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{"Exported an LPBS owner-native presentation package."}}
	})
	return (cliapp.Command{Name: "presentation-package-export", NeedsAPI: true, Description: "Export an authenticated LPBS presentation revision as an owner-native package [--variant SLUG --out DIR --revision REVISION]", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "variant", Required: true}, {Name: "out", Required: true}, {Name: "revision"}}}, Architecture: cliapp.CommandArchitecture{Primitive: cliapp.PrimitiveAction}}).WithPrimitive(op)
}

func materializeReferences(ctx context.Context, client connect.HTTPClient, baseURL string, p *Package, state *lpbsv1.PresentationRevisionState) {
	if p == nil {
		return
	}
	for i := range p.Manifest.Assets {
		a := &p.Manifest.Assets[i]
		path := ""
		wantMime := ""
		limit := int64(32 << 20)
		if strings.HasPrefix(a.URI, "/api/v1/presentation-assets/") && strings.HasSuffix(a.URI, ".png") && len(a.ContentSHA256) == 64 && a.MediaType == "image/png" {
			path = a.URI
			wantMime = "image/png"
		} else if strings.HasSuffix(a.ID, "/media_ref") && len(a.URI) == 64 && isHexDigest(a.URI) {
			if state != nil && p.Manifest.SourceRevision == state.GetDraftRevision() {
				path = "/api/v1/admin/presentation-media/" + url.PathEscape(p.Manifest.SourceVariant) + "/" + url.PathEscape(p.Manifest.SourceRevision) + "/" + url.PathEscape(a.URI)
			} else if state != nil && p.Manifest.SourceRevision == state.GetActiveRevision() {
				path = "/api/v1/presentation-media/" + url.PathEscape(p.Manifest.SourceVariant) + "/" + url.PathEscape(p.Manifest.SourceRevision) + "/" + url.PathEscape(a.URI)
			} else {
				a.Reason = "LPBS has no media read route for this historical revision; reference preserved"
				continue
			}
			wantMime = "video/mp4"
			limit = 256 << 20
		} else {
			continue
		}
		data, err := fetchVerifiedBytes(ctx, client, baseURL, path, a.ContentSHA256, wantMime, limit)
		if err != nil {
			a.Reason = "LPBS byte route unavailable or verification failed: " + err.Error()
			continue
		}
		if err := AddBlob(p, i, wantMime, data); err != nil {
			a.Reason = "LPBS byte verification failed: " + err.Error()
			continue
		}
		a.Reason = "source bytes included and hash-verified; rights and receiver publication qualification remain unverified"
	}
	refreshPortability(&p.Manifest)
}

func fetchVerifiedBytes(ctx context.Context, client connect.HTTPClient, baseURL, path, wantHash, wantMime string, limit int64) ([]byte, error) {
	origin, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || origin.Scheme == "" || origin.Host == "" {
		return nil, fmt.Errorf("invalid LPBS API origin")
	}
	relative, err := url.Parse(path)
	if err != nil || relative.IsAbs() || relative.Host != "" || relative.RawQuery != "" || relative.Fragment != "" || !strings.HasPrefix(path, "/api/v1/") {
		return nil, fmt.Errorf("unsafe owner byte route")
	}
	target := origin.ResolveReference(relative)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("owner byte route returned HTTP %d", resp.StatusCode)
	}
	actualMime, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || actualMime != wantMime {
		return nil, fmt.Errorf("owner byte route MIME was %q, expected %q", actualMime, wantMime)
	}
	if resp.ContentLength <= 0 || resp.ContentLength > limit {
		return nil, fmt.Errorf("owner byte route length is missing or exceeds %d bytes", limit)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != resp.ContentLength || int64(len(data)) > limit {
		return nil, fmt.Errorf("owner byte route length mismatch")
	}
	if Digest(data) != wantHash {
		return nil, fmt.Errorf("owner bytes do not match expected SHA-256")
	}
	etag := strings.Trim(resp.Header.Get("ETag"), "\"")
	if etag != wantHash {
		return nil, fmt.Errorf("owner ETag does not match expected SHA-256")
	}
	if wantMime == "image/png" && resp.Header.Get("X-Content-SHA256") != wantHash {
		return nil, fmt.Errorf("image owner hash header mismatch")
	}
	if wantMime == "image/png" && !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		return nil, fmt.Errorf("image owner response is not immutable")
	}
	return data, nil
}

func isHexDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func verifyCommand() cliapp.Command {
	op := cliapp.Action(func(op cliapp.OperationContext) (map[string]any, error) {
		dir := strings.TrimSpace(op.Flag("package"))
		if dir == "" {
			return nil, fmt.Errorf("--package is required")
		}
		p, err := Read(dir)
		if err != nil {
			return nil, err
		}
		doc, err := DecodeDocument(p)
		if err != nil {
			return nil, err
		}
		return map[string]any{"valid": true, "format": p.Manifest.Format, "source_variant": p.Manifest.SourceVariant, "package_sha256": p.Manifest.PackageSHA256, "document_sha256": p.Manifest.DocumentSHA256, "portability": p.Manifest.Portability, "asset_count": len(doc.GetAssets()), "publication_eligible": false}, nil
	}, func(cliapp.OperationContext, map[string]any) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{"Verified LPBS package identity and content hashes offline."}}
	})
	return (cliapp.Command{Name: "presentation-package-verify", Description: "Verify an LPBS presentation package offline [--package DIR]", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "package", Required: true}}}, Architecture: cliapp.CommandArchitecture{Primitive: cliapp.PrimitiveAction}}).WithPrimitive(op)
}

func importCommand(deps support.Dependencies) cliapp.Command {
	op := cliapp.Action(func(op cliapp.OperationContext) (map[string]any, error) {
		dir := strings.TrimSpace(op.Flag("package"))
		variant := strings.TrimSpace(op.Flag("variant"))
		if dir == "" || variant == "" {
			return nil, fmt.Errorf("--package and --variant are required")
		}
		p, err := Read(dir)
		if err != nil {
			return nil, err
		}
		doc, err := DecodeDocument(p)
		if err != nil {
			return nil, err
		}
		httpClient, baseURL, err := deps.AdminConnectHTTPClient()
		if err != nil {
			return nil, err
		}
		client := lpbsconnect.NewProductPresentationAdminServiceClient(httpClient, baseURL)
		if err := restoreLocalMedia(context.Background(), httpClient, baseURL, p); err != nil {
			return nil, err
		}
		current, err := client.GetPresentation(context.Background(), connect.NewRequest(&lpbsv1.GetPresentationRequest{VariantSlug: variant}))
		if err != nil {
			return nil, cliapp.WrapAPIError("read LPBS presentation generation", err, nil)
		}
		generation := uint64(0)
		if current.Msg.GetState() != nil {
			generation = current.Msg.GetState().GetGeneration()
		}
		saved, err := client.SaveDraft(context.Background(), connect.NewRequest(&lpbsv1.SavePresentationDraftRequest{VariantSlug: variant, ExpectedGeneration: generation, Document: doc}))
		if err != nil {
			return nil, cliapp.WrapAPIError("save LPBS presentation draft", err, nil)
		}
		return map[string]any{"variant": variant, "revision": saved.Msg.GetRevision(), "generation": saved.Msg.GetState().GetGeneration(), "document_sha256": p.Manifest.DocumentSHA256, "portability": p.Manifest.Portability, "publication_eligible": false}, nil
	}, func(cliapp.OperationContext, map[string]any) cliapp.MutationReport {
		return cliapp.MutationReport{Result: []string{"Imported the package through LPBS authenticated draft-save routes; publication remains owner-qualified."}}
	})
	return (cliapp.Command{Name: "presentation-package-import", NeedsAPI: true, Description: "Import or replace an LPBS variant draft from a verified owner-native package [--package DIR --variant SLUG]", Args: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "package", Required: true}, {Name: "variant", Required: true}}}, Architecture: cliapp.CommandArchitecture{Primitive: cliapp.PrimitiveAction}}).WithPrimitive(op)
}

func restoreLocalMedia(ctx context.Context, client connect.HTTPClient, baseURL string, p Package) error {
	if baseURL == "" {
		return fmt.Errorf("resolve authenticated LPBS upload route")
	}
	origin, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || origin.Scheme == "" || origin.Host == "" {
		return fmt.Errorf("invalid LPBS API origin")
	}
	target := origin.ResolveReference(&url.URL{Path: "/api/v1/admin/presentation-media"})
	for _, asset := range p.Manifest.Assets {
		if asset.Disposition != "bundled" || asset.MediaType != "video/mp4" || !strings.HasSuffix(asset.ID, "/media_ref") {
			continue
		}
		data, ok := p.Blobs[asset.BytesFile]
		if !ok || int64(len(data)) > maxAssetBytes || Digest(data) != asset.ContentSHA256 {
			return fmt.Errorf("bundled local video %q is missing or changed", asset.ID)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "video/mp4")
		req.ContentLength = int64(len(data))
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("upload bundled local video: %w", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("read local video upload result: %w", readErr)
		}
		if resp.StatusCode != http.StatusCreated {
			return fmt.Errorf("upload bundled local video returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var receipt struct {
			SHA256 string `json:"sha256"`
			Bytes  int64  `json:"bytes"`
			MIME   string `json:"mime"`
		}
		if err := json.Unmarshal(body, &receipt); err != nil {
			return fmt.Errorf("decode local video upload result: %w", err)
		}
		if receipt.SHA256 != asset.ContentSHA256 || receipt.Bytes != int64(len(data)) || receipt.MIME != "video/mp4" {
			return fmt.Errorf("LPBS did not confirm the exact bundled local video bytes")
		}
	}
	return nil
}
