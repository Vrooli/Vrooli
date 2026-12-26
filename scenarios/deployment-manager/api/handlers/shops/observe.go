package shops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"io"
	"net"

	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Resolve at dial time, including on redirects. Neither a private origin
// nor a private storage URL may stand in for a public customer's download.
func publicClient() *http.Client {
	dial := net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		for _, ip := range addresses {
			ip = ip.Unmap()

			if isPublicIP(ip) {
				return dial.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
		}
		return nil, errors.New("no public address")
	}}
	return &http.Client{Timeout: 3 * time.Minute, Transport: transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || r.URL.Scheme != "https" || r.URL.User != nil {
			return errors.New("unsafe public download redirect")
		}
		return nil
	}}
}

func isPublicIP(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !(ip.Is4() && ip.As4()[0] == 100 && ip.As4()[1]&192 == 64)
}

func observe(ctx context.Context, client *http.Client, origin, key string, q ramp.ShopRequest) (string, string, error) {
	if !strings.Contains(origin, "://") {
		origin = "https://" + origin
	}
	base, err := url.Parse(origin)
	expected := strings.TrimPrefix(q.Digest, "sha256:")
	_, digestErr := hex.DecodeString(expected)
	if digestErr != nil || err != nil || base.Scheme != "https" || base.User != nil || base.Hostname() == "" || q.Version == "" || len(expected) != 64 || q.Channel != "stable" {
		return "refused", "Choose a stable version with its SHA-256 and public HTTPS site.", nil
	}
	base.Path = "/api/v1/downloads"
	base.RawQuery = url.Values{"app": {key}, "platform": {q.Platform}}.Encode()

	return fetchPublicListing(ctx, client, base, key, q, expected)
}

func fetchPublicListing(ctx context.Context, client *http.Client, base *url.URL, key string, q ramp.ShopRequest, expected string) (string, string, error) {
	request, err := http.NewRequestWithContext(ctx, "GET", base.String(), nil)
	if err != nil {
		return "", "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	if response.StatusCode == 401 || response.StatusCode == 403 {
		return "needs_you", "Sign-in is required. An anonymous visitor could not verify this copy.", nil
	}
	if response.StatusCode == 404 {
		var failure struct {
			Message string `json:"message"`
			Error   string `json:"error"`
		}
		if json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&failure) == nil && (failure.Message == "Download not found for this platform." || failure.Error == "Download not found for this platform.") {
			return "closed", "The website has no download for this platform.", nil
		}
	}
	if response.StatusCode != 200 {
		return "", "", errors.New("public download unavailable")
	}

	return checkPublicListing(ctx, client, response.Body, key, q, expected)
}

func checkPublicListing(ctx context.Context, client *http.Client, body io.Reader, key string, q ramp.ShopRequest, expected string) (string, string, error) {
	var asset struct {
		App      string `json:"app_key"`
		Platform string `json:"platform"`
		Version  string `json:"release_version"`
		URL      string `json:"artifact_url"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&asset); err != nil {
		return "", "", err
	}
	if asset.App != key || asset.Platform != q.Platform || asset.Version != q.Version {
		return "stuck", "The public version does not match.", nil
	}

	return checkPublicDownload(ctx, client, asset.URL, expected)
}

func checkPublicDownload(ctx context.Context, client *http.Client, address, expected string) (string, string, error) {
	file, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil || file.URL.Scheme != "https" || file.URL.User != nil {
		return "", "", errors.New("invalid download URL")
	}
	download, err := client.Do(file)
	if err != nil {
		return "", "", err
	}
	defer download.Body.Close()
	if download.StatusCode != 200 {
		return "", "", errors.New("download unavailable")
	}
	hash := sha256.New()
	const limit = 8 << 30
	n, err := io.Copy(hash, io.LimitReader(download.Body, limit+1))
	if err != nil || n == 0 || n > limit {
		return "", "", errors.New("download incomplete")
	}
	if hex.EncodeToString(hash.Sum(nil)) != expected {
		return "stuck", "The downloaded file differs from the approved file.", nil
	}
	return "open", "Downloaded the public version and verified its SHA-256.", nil
}
