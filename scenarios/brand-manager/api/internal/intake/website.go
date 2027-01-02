// Package intake reads public site metadata and provides managed-library utilities.
package intake

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"brand-manager/internal/httpx"
	"golang.org/x/net/html"
)

type site struct {
	URL   string `json:"url"`
	Name  string `json:"name"`
	Line  string `json:"line"`
	Theme string `json:"theme"`
	Font  string `json:"font"`
	Logo  string `json:"logo,omitempty"`
	icons []string
}

func publicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		return false
	}
	for _, s := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(s).Contains(addr) {
			return false
		}
	}
	return addr.Is4() || netip.MustParsePrefix("2000::/3").Contains(addr)
}

// Check the resolved destination for each socket, including redirects and icon
// requests. Connecting through a proxy would defeat this check.
func checkSocket(_, address string, _ syscall.RawConn) error {
	p, err := netip.ParseAddrPort(address)
	if err != nil || !publicAddress(p.Addr()) || p.Port() != 443 {
		return errors.New("public HTTPS destinations only")
	}
	return nil
}

func allowed(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && u.Hostname() != "" && (u.Port() == "" || u.Port() == "443")
}

var client = &http.Client{
	Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second, Control: checkSocket}).DialContext, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 65536},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || !allowed(r.URL) {
			return errors.New("redirect refused")
		}
		return nil
	},
	Timeout: 8 * time.Second,
}

func readURL(ctx context.Context, u *url.URL, limit int64) ([]byte, *url.URL, error) {
	if !allowed(u) {
		return nil, nil, errors.New("use a public HTTPS address")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, errors.New("could not reach this public website")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil, fmt.Errorf("website returned %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, nil, errors.New("website content missing or too large")
	}
	return data, resp.Request.URL, nil
}

var font = regexp.MustCompile(`(?i)font-family:\s*["']?([a-z0-9 -]{2,50})`)
var color = regexp.MustCompile(`(?i)^#[a-f0-9]{6}$`)

func parsePage(raw string, base *url.URL) site {
	page := site{URL: base.String()}
	z := html.NewTokenizer(strings.NewReader(raw))
	var title string
	for {
		t := z.Next()
		if t == html.ErrorToken {
			break
		}
		if t != html.StartTagToken && t != html.SelfClosingTagToken {
			continue
		}
		page.consumeTag(z, &title)
	}
	if page.Name == "" {
		page.Name = title
	}
	if page.Name == "" {
		page.Name = base.Hostname()
	}
	page.Name = string([]rune(page.Name)[:min(150, len([]rune(page.Name)))])
	page.Line = string([]rune(page.Line)[:min(1000, len([]rune(page.Line)))])
	return page
}

func website(w http.ResponseWriter, r *http.Request) {
	var input struct{ URL string }
	if !decode(w, r, &input) {
		return
	}
	raw := strings.TrimSpace(input.URL)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || !allowed(u) || len(raw) > 4096 {
		httpx.WriteError(w, 400, "invalid_input", "Enter a public HTTPS address.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	data, base, err := readURL(ctx, u, 3<<20)
	if err != nil {
		httpx.WriteError(w, 422, "website_unavailable", err.Error())
		return
	}
	if !strings.HasPrefix(http.DetectContentType(data), "text/html") && !strings.Contains(strings.ToLower(string(data)), "<html") {
		httpx.WriteError(w, 422, "website_unavailable", "Expected an HTML page.")
		return
	}
	p := parsePage(string(data), base)
	p.loadLogo(ctx, base)
	send(w, p)
}

func (page *site) metadata(attrs map[string]string) {
	switch strings.ToLower(attrs["property"] + attrs["name"]) {
	case "og:site_name", "application-name":
		page.Name = attrs["content"]
	case "description", "og:description":
		page.Line = attrs["content"]
	case "theme-color":
		if color.MatchString(attrs["content"]) {
			page.Theme = attrs["content"]
		}
	}
}

func (page *site) iconLink(attrs map[string]string) {
	if href := attrs["href"]; href != "" && len(href) < 4096 {
		switch strings.ToLower(attrs["rel"]) {
		case "apple-touch-icon", "apple-touch-icon-precomposed":
			page.icons = append([]string{href}, page.icons...)
		case "shortcut icon", "icon":
			page.icons = append(page.icons, href)
		}
	}
}

func (page *site) consumeTag(z *html.Tokenizer, title *string) {
	token := z.Token()
	attrs := map[string]string{}
	for _, a := range token.Attr {
		attrs[a.Key] = strings.TrimSpace(a.Val)
	}
	switch token.Data {
	case "title":
		if z.Next() == html.TextToken {
			*title = strings.TrimSpace(string(z.Text()))
		}
	case "style":
		if z.Next() == html.TextToken && page.Font == "" {
			if m := font.FindSubmatch(z.Text()); m != nil {
				page.Font = string(m[1])
			}
		}
	case "meta":
		page.metadata(attrs)
	case "link":
		page.iconLink(attrs)
	}
}

func (p *site) loadLogo(ctx context.Context, base *url.URL) {
	for _, href := range append(p.icons[:min(4, len(p.icons))], "/favicon.ico") {
		icon, err := base.Parse(href)
		if err != nil {
			continue
		}
		data, _, err := readURL(ctx, icon, 1<<20)
		if err != nil {
			continue
		}
		switch mime := http.DetectContentType(data); mime {
		case "image/png", "image/jpeg", "image/webp", "image/x-icon", "image/vnd.microsoft.icon", "image/gif":
			p.Logo = "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
		if p.Logo != "" {
			break
		}
	}
}
