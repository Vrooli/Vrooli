package capture

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	_ "image/png"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/browsercapture"
	"golang.org/x/net/html"
)

type BrowserView struct {
	Evidence
	H1      string
	Actions map[string]string
	// Navigation comes from the same digest-checked Device Control bundle.
	Navigation []byte
}
type visitor struct {
	Schema                       string
	Status                       int
	Matches, Redirected, Settled bool
	Canonicals, Structured       int
	Actions                      []struct{ SHA256, Status, Reason string }
}

var errorPage = regexp.MustCompile("(?i)(temporarily unavailable|page is currently unavailable|page not found|access denied|checking your browser|just a moment|verify (you are|you're) human|service unavailable|attention required!|internal server error|site can.t be reached)")

func (b *BrowserView) inspect(raw []byte, marker string) bool {
	root, e := html.Parse(bytes.NewReader(raw))
	if e != nil {
		return false
	}
	var content, title, headline strings.Builder
	var walk func(*html.Node, bool, bool)
	walk = func(n *html.Node, inTitle, inH1 bool) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "textarea", "noscript", "template":
				return
			case "title":
				inTitle = true
			case "h1":
				inH1 = true
			}
		}
		if n.Type == html.TextNode {
			if inTitle {
				title.WriteString(n.Data)
				return
			}
			if inH1 {
				headline.WriteString(n.Data)
			}
			content.WriteString(n.Data + " ")
		}
		for child := range n.ChildNodes() {
			walk(child, inTitle, inH1)
		}
	}
	walk(root, false, false)
	b.H1 = strings.Join(strings.Fields(headline.String()), " ")
	text := strings.Join(strings.Fields(content.String()), " ")
	return text != "" && !errorPage.MatchString(title.String()+" "+b.H1+" "+text[:min(180, len(text))]) && strings.Contains(strings.ToLower(text), strings.ToLower(marker))
}

// A small derivative avoids copying multi-megabyte PNGs into project history.
func thumbnail(raw []byte) string {
	cfg, _, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 2560 || cfg.Height > 1600 {
		return ""
	}
	img, _, e := image.Decode(bytes.NewReader(raw))
	if e != nil {
		return ""
	}
	w := min(cfg.Width, 720)
	h := cfg.Height * w / cfg.Width
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			out.Set(x, y, img.At(x*cfg.Width/w, y*cfg.Height/h))
		}
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, out, &jpeg.Options{Quality: 82}) != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// A denied manifest never authorizes artifact reads. Map a known reason to
// fixed advice without echoing any text from the unverified document.
func withheldReason(envelope []byte) string {
	var reply struct {
		Manifest struct {
			Privacy struct {
				Status string `json:"redaction_status"`
				Reason string `json:"redaction_reason"`
			}
		}
	}
	if json.Unmarshal(envelope, &reply) == nil &&
		reply.Manifest.Privacy.Status == "partial" &&
		strings.HasPrefix(reply.Manifest.Privacy.Reason, "canvas:") {
		return "Device Control cannot check the privacy of canvas graphics. Verify the page manually."
	}
	return "Device Control withheld the view because privacy or capture integrity could not be confirmed."
}

func Browser(ctx context.Context, client browsercapture.Client, u *url.URL, marker string, width, height int) (b BrowserView) {
	b.Status = "unavailable"
	b.Detail = "Device Control could not capture this page. Retry the public check."
	envelope, e := client.Capture(ctx, "public", map[string]any{"url": u.String(), "width": width, "height": height, "verify_fragments": true})
	if e != nil {
		return
	}
	defer func() {
		if client.ReleasePublic(ctx, envelope) != nil {
			b.Status = "blocked"
			b.Detail = "Device Control could not confirm removal of its temporary capture."
		}
	}()
	m, e := browsercapture.Decode(envelope)
	if e != nil || m.GetSource().GetKind() != "url" || !m.GetPrivacy().GetExternal() || !m.GetPrivacy().GetEphemeral() {
		b.Status = "blocked"
		b.Detail = withheldReason(envelope)
		return
	}
	if m.GetSource().GetUrl() != u.String() {
		expected := *u
		q := expected.Query()
		for k, vs := range q {
			for i := range vs {
				q[k][i] = "[REDACTED]"
			}
		}
		expected.RawQuery = q.Encode()
		if m.GetSource().GetUrl() != expected.String() {
			b.Detail = "The capture belongs to another address."
			return
		}
	}
	if int(m.GetViewport().GetWidth()) != width || int(m.GetViewport().GetHeight()) != height {
		b.Detail = "The viewport did not match."
		return
	}
	b.ObservedAt = m.GetCapturedAt()
	if _, err := time.Parse(time.RFC3339Nano, b.ObservedAt); err != nil {
		return
	}
	payload, e := client.Artifact(ctx, m, "visitor-navigation", 16<<10)
	var v visitor
	if e != nil || json.Unmarshal(payload, &v) != nil || v.Schema != "visitor-navigation.v1" {
		b.Detail = "Device Control did not supply independent navigation evidence."
		return
	}
	b.HTTPStatus = v.Status
	b.Canonicals = &v.Canonicals
	b.Structured = &v.Structured
	if v.Status != 200 || !v.Matches || v.Redirected || !v.Settled {
		b.Detail = "The browser redirected, returned an error or never settled."
		return
	}
	raw, e := client.Artifact(ctx, m, "frozen-page", 5<<20)
	if e != nil {
		b.Detail = "The filtered browser document was withheld or incomplete."
		return
	}
	b.SHA256 = Digest(raw)
	if !b.inspect(raw, marker) {
		b.Detail = "The browser showed an empty, unexpected or unavailable page."
		b.H1 = ""
		return
	}
	if m.Lenses["L1"].GetStatus() != "present" || m.Lenses["L0"].GetStatus() != "present" {
		b.Detail = "Device Control reported incomplete resources or a partial view."
		return
	}
	pixels, e := client.Artifact(ctx, m, "pixels", 20<<20)
	if e != nil {
		return
	}
	b.Screenshot = thumbnail(pixels)
	if b.Screenshot == "" {
		return
	}
	b.Actions = map[string]string{}
	for _, a := range v.Actions {
		if len(a.SHA256) != 64 {
			continue
		}
		if a.Status == "pass" && a.Reason == "visible-target" && b.Actions[a.SHA256] != "fail" {
			b.Actions[a.SHA256] = "pass"
		}
		if a.Status == "fail" {
			b.Actions[a.SHA256] = "fail"
		}
	}
	b.Navigation = payload
	b.Status = "ok"
	b.Detail = "Settled public view. Device Control completed redaction."
	return
}

// ActionStatus replays the Device Control navigation artifact without using
// the network. Only a verified, visible target can establish a successful visit.
func ActionStatus(b []byte, key string) string {
	var v visitor
	if key == "" || json.Unmarshal(b, &v) != nil || v.Schema != "visitor-navigation.v1" || v.Status != 200 || v.Redirected || !v.Settled || !v.Matches {
		return "unknown"
	}
	state := "unknown"
	for _, a := range v.Actions {
		if a.SHA256 != key {
			continue
		}
		if a.Status == "fail" {
			return "fail"
		}
		if a.Status == "pass" && a.Reason == "visible-target" {
			state = "pass"
		}
	}
	return state
}
