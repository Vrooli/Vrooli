package shops

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

const chromeOrigin = "https://chromewebstore.googleapis.com"

type revision struct {
	State                string
	DistributionChannels []struct{ CrxVersion string }
}

func (r revision) matches(version string) bool {
	for _, ch := range r.DistributionChannels {
		if ch.CrxVersion == version {
			return true
		}
	}
	return false
}

type chromeStatus struct {
	TakenDown, Warned                                        bool
	Name, ItemID, LastAsyncUploadState                       string
	SubmittedItemRevisionStatus, PublishedItemRevisionStatus revision
}

func chromeToken(publisher string) (string, error) {
	a, err := authority.Default()
	if err != nil {
		return "", err
	}
	id, err := authority.ParseIdentity("chrome-web-store/publisher/" + publisher)
	if err != nil {
		return "", err
	}
	return a.Require(id, "access_token")
}

func (a Destination) request(ctx context.Context, method, address, token, mime string, body []byte, result any) error {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	r, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode/100 != 2 {
		return fmt.Errorf("destination returned HTTP %d", r.StatusCode)
	}
	if result == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(result)
}

// Ask the package owner to re-open the archive and verify the manifest key.
// The browser item, the app and the hash must all match before an upload.
func (a Destination) extension(ctx context.Context, c destinationConfig, app string, download bool) ([]byte, error) {
	base, err := a.Resolve(ctx, "scenario-to-extension")
	if err != nil {
		return nil, err
	}
	base = strings.TrimRight(base, "/") + "/api/v1/extension/"
	var status struct {
		App string `json:"scenario_name"`
		SHA string `json:"artifact_sha256"`
	}
	if err := a.request(ctx, "GET", base+"status/"+c.Build, "", "", nil, &status); err != nil || status.App != app || status.SHA != c.SHA {
		return nil, errors.New("wrong build")
	}

	return a.extensionArchive(ctx, base, c, download)
}

func (a Destination) extensionArchive(ctx context.Context, base string, c destinationConfig, download bool) ([]byte, error) {
	var meta struct {
		Item    string `json:"extension_id"`
		SHA     string `json:"artifact_sha256"`
		Size    int64  `json:"artifact_bytes"`
		Version string
	}
	if err := a.request(ctx, "GET", base+"artifact/"+c.Build+"/metadata?expected_digest="+c.SHA, "", "", nil, &meta); err != nil || meta.Item != c.Item || meta.Version != c.Version || meta.SHA != c.SHA || meta.Size < 1 || meta.Size > 128<<20 {
		return nil, errors.New("wrong extension")
	}
	if !download {
		return nil, nil
	}

	return a.downloadExtension(ctx, base, c, meta.Size)
}

func (a Destination) downloadExtension(ctx context.Context, base string, c destinationConfig, size int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", base+"download/"+c.Build, nil)
	if err != nil {
		return nil, err
	}
	r, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, size+1))
	if r.StatusCode != 200 || err != nil || int64(len(b)) != size || fmt.Sprintf("%x", sha256.Sum256(b)) != c.SHA {
		return nil, errors.New("archive changed")
	}
	return b, nil
}

func (a Destination) chrome(ctx context.Context, c destinationConfig, q ramp.ShopRequest) (string, string, error) {
	switch q.Action {
	case "restore":
		return refused("Submit a corrected extension with a higher version. Chrome cannot replace this version in place.")
	case "withdraw":
		return refused("Unpublish this item in the Chrome developer dashboard, then check the store again.")
	case "check", "pack", "put":
		data, err := a.extension(ctx, c, q.App, q.Action == "put")
		if err != nil {
			return refused("Check the extension owner’s build, version, item ID and ZIP digest.")
		}
		if q.Action != "put" {
			return "ready", "The verified ZIP matches this app and Chrome item.", nil
		}
		return a.chromeRemote(ctx, c, q, data)
	case "submit", "open", "halt", "status", "observe":
		return a.chromeRemote(ctx, c, q, nil)
	default:
		return refused("Choose a Chrome store action.")
	}
}

func (a Destination) chromeRemote(ctx context.Context, c destinationConfig, q ramp.ShopRequest, data []byte) (string, string, error) {
	if a.token == nil {
		a.token = chromeToken
	}
	token, err := a.token(c.Publisher)
	if err != nil || token == "" {
		return refused("Connect the publisher’s Chrome Web Store account.")
	}
	name := "publishers/" + c.Publisher + "/items/" + c.Item
	endpoint := chromeOrigin + "/v2/" + name + ":"
	var s chromeStatus
	if err := a.request(ctx, "GET", endpoint+"fetchStatus", token, "", nil, &s); err != nil || s.Name != name || s.ItemID != "" && s.ItemID != c.Item {
		return refused("Could not verify the Chrome item or publisher.")
	}
	if s.TakenDown || s.Warned {
		return "stuck", "Check the policy notice in the Chrome dashboard.", nil
	}

	return a.applyChrome(ctx, c, q, s, token, data)
}

func (s chromeStatus) active() bool {
	sub := s.SubmittedItemRevisionStatus
	return sub.State == "PENDING_REVIEW" || sub.State == "STAGED"
}

func (a Destination) applyChrome(ctx context.Context, c destinationConfig, q ramp.ShopRequest, s chromeStatus, token string, data []byte) (string, string, error) {
	endpoint := chromeOrigin + "/v2/" + s.Name + ":"
	switch q.Action {
	case "put":
		return a.uploadChrome(ctx, c, s, token, data)
	case "submit", "open":
		return a.publishChrome(ctx, c, q, s, token, endpoint)
	case "halt":
		if !s.active() || !s.SubmittedItemRevisionStatus.matches(c.Version) {
			return refused("Only the pending submission for this version can be cancelled.")
		}
		if err := a.request(ctx, "POST", endpoint+"cancelSubmission", token, "application/json", []byte("{}"), nil); err != nil {
			return "", "", err
		}
		return "halted", "Cancellation requested. Check the review status before submitting again.", nil
	}

	return a.chromeVisibility(ctx, c, q, s)
}

func (a Destination) uploadChrome(ctx context.Context, c destinationConfig, s chromeStatus, token string, data []byte) (string, string, error) {
	name := s.Name
	if s.active() || s.PublishedItemRevisionStatus.matches(c.Version) || s.LastAsyncUploadState == "IN_PROGRESS" {
		return refused("A review, upload or published copy already exists. Check Chrome before uploading.")
	}
	var result struct{ Name, UploadState, CrxVersion string }
	if err := a.request(ctx, "POST", chromeOrigin+"/upload/v2/"+name+":upload", token, "application/zip", data, &result); err != nil {
		return "", "", err
	}
	if result.Name != name || result.UploadState != "SUCCEEDED" || result.CrxVersion != c.Version {
		return "not_sure", "Check the upload and version in Chrome before submitting.", nil
	}
	return "ready_to_send", "Chrome accepted the exact ZIP. It has not been submitted for review.", nil
}

func (a Destination) publishChrome(ctx context.Context, c destinationConfig, q ramp.ShopRequest, s chromeStatus, token, endpoint string) (string, string, error) {
	last, err := a.Ledger.LastTransfer(ctx, q)
	if err != nil || !sameChromeTransfer(last, q) {
		return refused("Verify this version’s upload receipt first.")
	}
	mode := "STAGED_PUBLISH"
	if q.Action == "submit" {
		if !s.canSubmit(last, q.Version) {
			return refused("Verify the uploaded draft and clear any pending review first.")
		}
	} else {
		sub := s.SubmittedItemRevisionStatus
		if !sub.canPublish(last, c.Version) {
			return refused("Check the exact version approved by Chrome first.")
		}
		mode = "DEFAULT_PUBLISH"
	}
	body, _ := json.Marshal(map[string]any{"publishType": mode, "blockOnWarnings": true})
	if err := a.request(ctx, "POST", endpoint+"publish", token, "application/json", body, nil); err != nil {
		return "", "", err
	}
	if q.Action == "submit" {
		return "in_review", "Submitted for staged review. Public release remains separate.", nil
	}
	return "waiting", "Chrome received the publication request. Check the published revision.", nil
}

func sameChromeTransfer(last *ramp.ShopReceipt, q ramp.ShopRequest) bool {
	return last != nil && last.Profile == q.Profile && last.ApprovalID == q.ApprovalID && last.Digest == q.Digest && last.Version == q.Version
}

func (s chromeStatus) canSubmit(last *ramp.ShopReceipt, version string) bool {
	return last.Action == "put" && last.State == "ready_to_send" && !s.active() && !s.PublishedItemRevisionStatus.matches(version) && (s.LastAsyncUploadState == "" || s.LastAsyncUploadState == "SUCCEEDED")
}

func (a Destination) chromeVisibility(ctx context.Context, c destinationConfig, q ramp.ShopRequest, s chromeStatus) (string, string, error) {
	sub, pub := s.SubmittedItemRevisionStatus, s.PublishedItemRevisionStatus

	if pub.State == "PUBLISHED" && pub.matches(c.Version) {
		if q.Action == "observe" {
			if !a.publicItem(ctx, c.Item) {
				return "not_sure", "Chrome reports a published version but the public listing could not be verified.", nil
			}
			return "listed", "The public listing is visible and Chrome reports this version published. Installation is unverified.", nil
		}
		return "waiting", "Published according to Chrome. Check the public installation.", nil
	}
	// Chrome reports versions, not ZIP digests. Join the exact local
	// transfer before exposing the next decision. Observation alone cannot
	// authorize publishing someone else's staged upload.
	last, err := a.Ledger.LastTransfer(ctx, q)
	matched := err == nil && sameChromeTransfer(last, q)
	if sub.matches(c.Version) {
		switch sub.State {
		case "PENDING_REVIEW":
			return "in_review", "Chrome is reviewing this version.", nil
		case "STAGED":
			if matched && last.Action == "open" {
				return "waiting", "Publication was requested. Check again when Chrome updates the public listing.", nil
			}
			if !matched || !sub.canPublish(last, c.Version) {
				return "needs_you", "Chrome shows a staged version, but its submission receipt is missing. Check the publisher dashboard.", nil
			}
			return "ready", "Chrome approved this staged version. Public release needs confirmation.", nil
		case "REJECTED":
			return "stuck", "Chrome rejected the submission. Read the review and correct the extension.", nil
		case "CANCELLED":
			return "halted", "Chrome cancelled the submission.", nil
		}
	}
	if matched && s.canSubmit(last, c.Version) && s.LastAsyncUploadState == "SUCCEEDED" && sub.State == "" {
		return "ready_to_send", "Chrome accepted the private ZIP. Send it for review when the listing is complete.", nil
	}
	return "needs_you", "Check the publisher dashboard. Chrome did not confirm this version.", nil
}

// A publisher status is private evidence. Require an anonymous listing on
// the expected origin before showing even partial public availability.
func (a Destination) publicItem(ctx context.Context, item string) bool {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://chromewebstore.google.com/detail/"+item, nil)
	if err != nil {
		return false
	}
	response, err := a.public.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	u := response.Request.URL
	if response.StatusCode != 200 || u.Host != "chromewebstore.google.com" || !strings.HasSuffix(u.Path, "/"+item) {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return false
	}
	canonical := regexp.MustCompile(`(?i)<link\b[^>]*\brel=["']canonical["'][^>]*\bhref=["']https://chromewebstore\.google\.com/detail/(?:[^/"']+/)?` + regexp.QuoteMeta(item) + `["']`)
	return canonical.Match(b)
}

func (sub revision) canPublish(last *ramp.ShopReceipt, version string) bool {
	return last.Action == "submit" && last.State == "in_review" && sub.State == "STAGED" && sub.matches(version)
}
