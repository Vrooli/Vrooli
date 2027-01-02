package browseraccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

type chromeSession struct {
	SharedTab string `json:"shared_tab,omitempty"`
	SessionID string `json:"session_id"`
	Mode      string `json:"mode"`
	Reused    bool   `json:"reused"`
}

type chromeAvailability struct {
	Available bool   `json:"available"`
	SessionID string `json:"session_id,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Reused    bool   `json:"reused"`
	Reason    string `json:"reason,omitempty"`
}

// probeChrome checks whether an opted-in Chrome host can serve this run
// without creating a tab share prompt or mutating the session inventory.
func probeChrome(ctx context.Context, client *http.Client, resolve func(context.Context) (string, error), token string) (chromeAvailability, error) {
	base, err := resolve(ctx)
	if err != nil {
		return chromeAvailability{}, errors.New("cannot locate Web Console for Chrome")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/browser/hosts/agent", nil)
	if err != nil || req.URL.User != nil || req.URL.Hostname() == "" || (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.RawQuery != "" || req.URL.Fragment != "" {
		return chromeAvailability{}, errors.New("invalid Web Console endpoint")
	}
	req.Header.Set("X-Agent-Identity-Token", token)
	isolated := *client
	isolated.Jar = nil
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := isolated.Do(req)
	if err != nil {
		return chromeAvailability{}, errors.New("Web Console Chrome probe failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if err != nil {
		return chromeAvailability{}, errors.New("cannot read Web Console Chrome response")
	}
	var availability chromeAvailability
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || json.Unmarshal(data, &availability) != nil {
		return chromeAvailability{}, errors.New("Web Console Chrome probe unavailable")
	}
	if availability.Available && availability.SessionID != "" && (!chromeSessionID.MatchString(availability.SessionID) || availability.Mode != "user_attached") {
		return chromeAvailability{}, errors.New("Web Console returned an invalid Chrome session")
	}
	return availability, nil
}

var chromeSessionID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func connectChrome(ctx context.Context, client *http.Client, resolve func(context.Context) (string, error), token, startURL, sharedTab string) (*chromeSession, error) {
	if startURL != "" {
		target, err := url.Parse(startURL)
		if err != nil || target.Hostname() == "" || target.User != nil || (target.Scheme != "https" && target.Scheme != "http") {
			return nil, errors.New("chrome requires an absolute HTTP(S) URL without embedded credentials")
		}
	}
	base, err := resolve(ctx)
	if err != nil {
		return nil, errors.New("cannot locate Web Console for Chrome")
	}
	body := "{}"
	if sharedTab != "" {
		body = fmt.Sprintf(`{"shared_tab":%q}`, sharedTab)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/browser/hosts/agent", strings.NewReader(body))
	if err != nil || req.URL.User != nil || req.URL.Hostname() == "" || (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.RawQuery != "" || req.URL.Fragment != "" {
		return nil, errors.New("invalid Web Console endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Agent-Identity-Token", token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Web Console Chrome connection failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if err != nil {
		return nil, errors.New("cannot read Web Console Chrome response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var failure struct {
			Error           string `json:"error"`
			ApprovalPending bool   `json:"approval_pending"`
		}
		if json.Unmarshal(data, &failure) == nil {
			if failure.ApprovalPending && (failure.Error == "chrome_offline" || failure.Error == "chrome_opt_in_required") {
				return nil, fmt.Errorf("%s. A request to share a Chrome tab is waiting in the Web Console conversation. Retry only after the person approves and shares the intended tab", failure.Error)
			}
			switch failure.Error {
			case "chrome_offline", "chrome_opt_in_required", "chrome_busy", "chrome_timeout", "chrome_identity_required":
				return nil, errors.New(failure.Error)
			}
		}
		return nil, fmt.Errorf("Web Console Chrome request returned HTTP %d", resp.StatusCode)
	}
	var session chromeSession
	if json.Unmarshal(data, &session) != nil || !chromeSessionID.MatchString(session.SessionID) || session.Mode != "user_attached" || session.SessionID == token {
		return nil, errors.New("Web Console did not confirm a Chrome session")
	}
	if sharedTab != "" && session.SharedTab != sharedTab {
		return nil, errors.New("Web Console did not confirm the requested shared tab")
	}
	return &session, nil
}
