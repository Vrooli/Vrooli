package shops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
)

// The redirect policy belongs to the credential boundary. Keep it even when
// the transport or timeout is injected by the host.
func privateClient(base *http.Client) *http.Client {
	c := http.Client{Timeout: 60 * time.Second}
	if base != nil {
		c = *base
	}
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

type destinationAPI struct {
	origin        url.URL
	client        *http.Client
	authorization string
}

// Local discovery owns the port. Do not accept arbitrary hostnames, paths,
// credentials or query parameters as part of that authority.
func ownerOrigin(raw string) (url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSuffix(raw, "/") != u.Scheme+"://"+u.Host {
		return url.URL{}, errors.New("invalid local owner address")
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil || port == 0 {
		return url.URL{}, errors.New("invalid local owner port")
	}
	host := u.Hostname()
	switch host {
	case "localhost":
		host = "127.0.0.1"
	case "127.0.0.1", "::1":
	default:
		return url.URL{}, errors.New("local owner must use loopback")
	}
	return url.URL{Scheme: u.Scheme, Host: net.JoinHostPort(host, strconv.Itoa(int(port)))}, nil
}

func (a Destination) ownerAPI(ctx context.Context, service, session string) (destinationAPI, error) {
	if service != "scenario-to-plugin" && service != "scenario-to-extension" {
		return destinationAPI{}, errors.New("unknown packaging owner")
	}
	if a.Resolve == nil {
		a.Resolve = discovery.ResolveScenarioURLDefault
	}
	raw, err := a.Resolve(ctx, service)
	if err != nil {
		return destinationAPI{}, err
	}
	origin, err := ownerOrigin(raw)
	if err != nil {
		return destinationAPI{}, err
	}
	api := destinationAPI{client: privateClient(a.client), origin: origin}
	if service == "scenario-to-plugin" {
		api.authorization = session
	}
	return api, nil
}

func (a Destination) chromeAPI(token string) destinationAPI {
	return destinationAPI{origin: url.URL{Scheme: "https", Host: "chromewebstore.googleapis.com"}, client: privateClient(a.client), authorization: "Bearer " + token}
}

// Each adapter provides a resource path and URL parameters separately.
// Never resolve a caller-supplied URL reference against a trusted server.
var apiPath = regexp.MustCompile(`^/[A-Za-z0-9_:-]+(/[A-Za-z0-9_:-]+)*$`)

func (api destinationAPI) send(ctx context.Context, method, path string, query url.Values, mime string, body []byte) (*http.Response, error) {
	if !apiPath.MatchString(path) || (method != http.MethodGet && method != http.MethodPost) {
		return nil, errors.New("invalid destination route")
	}
	req, err := http.NewRequestWithContext(ctx, method, api.origin.String(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.URL.Path = path
	req.URL.RawQuery = query.Encode()
	if api.authorization != "" {
		req.Header.Set("Authorization", api.authorization)
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	return api.client.Do(req)
}

func (api destinationAPI) request(ctx context.Context, method, path string, query url.Values, mime string, body []byte, result any) error {
	res, err := api.send(ctx, method, path, query, mime, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("destination returned HTTP %d", res.StatusCode)
	}
	if result == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(result)
}
