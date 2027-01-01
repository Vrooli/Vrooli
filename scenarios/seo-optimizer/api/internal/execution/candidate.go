package execution

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Change is an exact attribute replacement on the reviewed response. No
// document bytes or active markup enter the public artifact view.
type Change struct {
	TaskID string `json:"taskId"`
	From   string `json:"from"`
	To     string `json:"to"`
}
type Candidate struct {
	BaseDigest      string   `json:"baseDigest"`
	CandidateDigest string   `json:"candidateDigest"`
	Changes         []Change `json:"changes"`
	Checks          []string `json:"checks"`
}
type Link struct{ Href, Status string }

func Propose(raw []byte, address string, tasks []Task, links []Link) *Candidate {
	page, err := url.Parse(address)
	if err != nil || page.Host == "" || page.User != nil || len(raw) == 0 || len(raw) > 4<<20 {
		return nil
	}
	page.Fragment = ""
	page.RawFragment = ""
	root, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	base := page
	ids := map[string]int{}
	refs := map[string]int{}
	found := false
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		for _, a := range n.Attr {
			switch {
			case a.Key == "id":
				ids[a.Val]++
			case n.Data == "a" && a.Key == "href":
				refs[a.Val]++
			case n.Data == "base" && a.Key == "href" && !found:
				found = true
				if u, e := page.Parse(a.Val); e == nil {
					base = u
				}
			}
		}
	}
	candidate := &Candidate{BaseDigest: Digest(raw), Checks: []string{}}
	added := map[string]bool{}
	for i, l := range links {
		if l.Status != "fail" || !strings.HasPrefix(l.Href, "#") || len(l.Href) > 500 || added[l.Href] || refs[l.Href] != 1 {
			continue
		}
		target, e := page.Parse(l.Href)
		if e != nil || target.Fragment == "" || ids[target.Fragment] != 1 {
			continue
		}
		actual, e := base.Parse(l.Href)
		if e != nil || actual.String() == target.String() {
			continue
		}
		for _, t := range tasks {
			if t.ID != "capture-navigation" && t.ID != "capture-link-"+strconv.Itoa(i) {
				continue
			}
			candidate.Changes = append(candidate.Changes, Change{t.ID, l.Href, target.String()})
			added[l.Href] = true
		}
		if len(added) > 8 {
			return nil
		}
	}
	if len(candidate.Changes) == 0 {
		return nil
	}
	patched := replace(raw, candidate.Changes)
	if bytes.Equal(raw, patched) {
		return nil
	}
	candidate.CandidateDigest = Digest(patched)
	return candidate
}

// Preserve every byte outside affected start tags, including templates and scripts.
func replace(raw []byte, changes []Change) []byte {
	z := html.NewTokenizer(bytes.NewReader(raw))
	var b bytes.Buffer
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		tokenBytes := bytes.Clone(z.Raw())
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			t := z.Token()
			if t.Data == "a" {
				for i, a := range t.Attr {
					if a.Key != "href" {
						continue
					}
					for _, change := range changes {
						if a.Val == change.From {
							t.Attr[i].Val = change.To
							tokenBytes = []byte(t.String())
							break
						}
					}
				}
			}
		}
		b.Write(tokenBytes)
	}
	return b.Bytes()
}

// Only navigation structure reaches the browser. Drop scripts, CSS, URL
// loaders, forms, remote fonts, handlers and content outside the assertion.
func projection(data []byte) string {
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "iframe", "object", "template", "noscript", "svg", "math":
				return
			}
			tag := "div"
			switch n.Data {
			case "base", "a", "main", "section", "h1", "p", "span":
				tag = n.Data
			}
			b.WriteString("<" + tag)
			for _, a := range n.Attr {
				switch a.Key {
				case "id", "hidden", "inert", "tabindex", "target", "download":
				case "href":
					if tag != "a" && tag != "base" {
						continue
					}
				default:
					continue
				}
				b.WriteString(" " + a.Key + "=\"" + html.EscapeString(a.Val) + "\"")
			}
			b.WriteString(">")
			if tag == "base" {
				return
			}
			if tag == "a" {
				b.WriteString("Open")
			}
			defer b.WriteString("</" + tag + ">")
		} else if n.Type == html.TextNode && strings.TrimSpace(n.Data) != "" {
			b.WriteString("Text")
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(root)
	return b.String()
}

//go:embed verify.py
var verifier string

func (c *Candidate) Verify(ctx context.Context, address string, raw []byte) bool {
	if c.BaseDigest != Digest(raw) {
		c.Checks = []string{"Source changed or expired. Capture again."}
		return false
	}
	patched := replace(raw, c.Changes)
	if Digest(patched) != c.CandidateDigest {
		c.Checks = []string{"Candidate changed. Review again."}
		return false
	}
	body, _ := json.Marshal(map[string]any{"url": address, "before": projection(raw), "after": projection(patched), "changes": c.Changes})
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-c", verifier)
	cmd.Stdin = bytes.NewReader(body)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil || json.Unmarshal(out, &c.Checks) != nil || len(c.Checks) != len(c.Changes)*2 {
		c.Checks = []string{"Browser check unavailable. Recheck the private replacement before applying."}
		return false
	}
	for _, s := range c.Checks {
		if !strings.HasPrefix(s, "Passed") {
			return false
		}
	}
	return true
}

func (b *Batch) Check(ctx context.Context, address string, raw []byte) {
	if b.Candidate == nil || !b.Has("test") {
		return
	}
	passed := b.Candidate.Verify(ctx, address, raw)
	for i, item := range b.Items {
		if item.State != "prepared" {
			continue
		}
		item.Check = strings.Join(b.Candidate.Checks, "\n")
		if passed {
			item.State = "preview_passed"
			item.Detail = fmt.Sprintf("Verified %d private navigation checks. Recheck the full site after integration.", len(b.Candidate.Checks))
		} else {
			item.State = "failed"
			item.Detail = "Private check incomplete. No live changes."
		}
		b.Items[i] = item
		b.Record(item.State, item.ID, item.Detail)
	}
}
