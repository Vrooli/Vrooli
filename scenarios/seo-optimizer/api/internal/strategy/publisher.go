package strategy

import (
	"bytes"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	"seo-optimizer-api/internal/capture"
)

// PublisherReview describes only the initial response. Nothing in it authorizes
// a contribution or establishes that a visitor actually saw or used a link.
type PublisherReview struct {
	Source       string   `json:"source"`
	Target       string   `json:"target"`
	ObservedAt   string   `json:"observedAt"`
	SourceDigest string   `json:"sourceDigest"`
	Coverage     int      `json:"coverage"`
	OtherPages   int      `json:"otherPages"`
	Exact        int      `json:"exact"`
	Result       string   `json:"result"`
	Detail       string   `json:"detail"`
	Rel          string   `json:"rel,omitempty"`
	Placement    string   `json:"placement,omitempty"`
	Clues        []string `json:"clues"`
}

func SameSite(a, b *url.URL) bool {
	host := func(u *url.URL) string {
		return strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), ".")
	}
	return host(a) == host(b)
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func excluded(n *html.Node) bool {
	switch n.Data {
	case "script", "style", "template", "noscript", "svg", "head":
		return true
	}
	for _, a := range n.Attr {
		if a.Key == "hidden" || a.Key == "aria-hidden" && a.Val == "true" {
			return true
		}
	}
	return false
}
func label(n *html.Node) string {
	if v := attr(n, "aria-label"); v != "" {
		return v
	}
	var b strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
			b.WriteString(" ")
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var editorial = regexp.MustCompile(`(?i)\b(submit|submissions?|contribut(e|ing|ions?)|write for us|guidelines|selection criteria|eligibility|add your|pull request|propose|editorial)\b`)
var paid = regexp.MustCompile(`(?i)\b(sponsored|advertising|paid listings?|advertise|link exchange)\b`)

func InspectPublisher(source, target *url.URL, raw []byte, now time.Time) (PublisherReview, error) {
	out := PublisherReview{Source: source.String(), Target: target.String(), ObservedAt: now.UTC().Format(time.RFC3339), SourceDigest: capture.Digest(raw), Result: "Inconclusive", Detail: "No exact link in the source. Check the rendered page and redirects before inferring a loss.", Clues: []string{}}
	if SameSite(source, target) {
		return out, errors.New("choose an external publisher")
	}
	root, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return out, err
	}
	base := source
	for n := range root.Descendants() {
		if n.Type == html.ElementNode && n.Data == "base" && attr(n, "href") != "" {
			if u, e := source.Parse(attr(n, "href")); e == nil {
				base = u
			}
			break
		}
	}
	var contribution, commercial string
	var scan func(*html.Node, string)
	scan = func(n *html.Node, placement string) {
		if n.Type == html.ElementNode {
			if excluded(n) {
				return
			}
			switch n.Data {
			case "article", "main", "footer", "nav", "aside", "header":
				placement = n.Data
			}
			if n.Data == "a" && attr(n, "href") != "" {
				out.Coverage++
				u, err := base.Parse(strings.TrimSpace(attr(n, "href")))
				if err == nil && SameSite(target, u) {
					normalized, err := capture.PublicURL(u.String())
					if err == nil && normalized.String() == target.String() {
						out.Exact++
						if out.Exact == 1 {
							out.Result = "Link observed in source"
							text := []rune(label(n))
							out.Detail = string(text[:min(len(text), 120)]) + " · " + target.String()
							out.Rel = strings.Join(strings.Fields(attr(n, "rel")), " ")
							if len(out.Rel) > 100 {
								out.Rel = "Long relationship field · review source"
							}
							out.Placement = placement
						}
					} else {
						out.OtherPages++
					}
				}
			}
		}
		if n.Type == html.TextNode {
			text := strings.Join(strings.Fields(n.Data), " ")
			// Store a short locator, never a publisher's article or arbitrary markup.
			if contribution == "" {
				contribution = editorial.FindString(text)
			}
			if commercial == "" {
				commercial = paid.FindString(text)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			scan(c, placement)
		}
	}
	scan(root, "body")
	if contribution != "" {
		out.Clues = append(out.Clues, "Look for “"+contribution+"” on the page and confirm who can contribute.")
	}
	if commercial != "" {
		out.Clues = append(out.Clues, "The page mentions “"+commercial+"”. Separate paid options from editorial review.")
	}
	if out.OtherPages > 0 {
		out.Clues = append(out.Clues, "This publisher links elsewhere on your site. Check whether that page already answers the question.")
	}
	if out.Exact > 0 {
		out.Clues = append(out.Clues, "An exact source link exists. Verify its visibility and destination before proposing another listing.")
	}
	return out, nil
}
