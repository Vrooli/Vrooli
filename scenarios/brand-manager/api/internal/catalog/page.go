package catalog

import (
	"bytes"
	"encoding/json"
	"html"
	"os"
	"strings"

	web "golang.org/x/net/html"
)

type tag struct {
	attrs      map[string]string
	start, end int
}
type page struct {
	raw          []byte
	title        string
	titleTag     tag
	meta         map[string]tag
	links        []tag
	close        int
	manifestHref string
	manifestPath string
	manifestRaw  []byte
	manifest     map[string]any
}

// Keep offsets into the original document so previews only rewrite requested
// metadata. Tokenization ignores commented tags and handles either quote style.
func parsePage(root *os.Root) *page {
	return parseDocument(root, read(root, "ui/index.html"))
}

func parseDocument(root *os.Root, b []byte) *page {
	p := &page{raw: b, meta: map[string]tag{}, close: -1}
	z := web.NewTokenizer(bytes.NewReader(p.raw))
	pos := 0
	for {
		kind := z.Next()
		if kind == web.ErrorToken {
			break
		}
		t := tag{start: pos, end: pos + len(z.Raw()), attrs: map[string]string{}}
		pos = t.end
		token := z.Token()
		if kind == web.EndTagToken && token.Data == "head" {
			p.close = t.start
			break
		}
		if kind != web.StartTagToken && kind != web.SelfClosingTagToken {
			continue
		}
		for _, a := range token.Attr {
			t.attrs[a.Key] = strings.TrimSpace(a.Val)
		}
		pos = p.consumeTag(root, z, token.Data, t)
	}
	return p
}

func (p *page) consumeTag(root *os.Root, z *web.Tokenizer, name string, t tag) int {
	pos := t.end
	switch name {
	case "title":
		kind := z.Next()
		pos += len(z.Raw())
		if kind == web.TextToken {
			p.title = strings.TrimSpace(string(z.Text()))
			t.start = t.end
			t.end = pos
			p.titleTag = t
		} else if kind == web.EndTagToken {
			t.start = t.end
			p.titleTag = t
		}
	case "meta":
		key := strings.ToLower(first(t.attrs["property"], t.attrs["name"]))
		if _, seen := p.meta[key]; !seen {
			p.meta[key] = t
		}
	case "link":
		if strings.EqualFold(t.attrs["rel"], "manifest") {
			if p.manifestHref != "" {
				break
			}
			p.manifestHref = strings.TrimSpace(t.attrs["href"])
			p.manifestPath = publicPath(p.manifestHref)
			p.manifestRaw = read(root, p.manifestPath)
			if json.Unmarshal(p.manifestRaw, &p.manifest) != nil {
				p.manifest = nil
			}
		}
		p.links = append(p.links, t)
	}
	return pos
}

func (p *page) content(key string) string { return p.meta[key].attrs["content"] }

func first(values ...string) string {
	for _, s := range values {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func text(m map[string]any, key string) string { v, _ := m[key].(string); return strings.TrimSpace(v) }

func metaTag(key, value string) string {
	attr := "name"
	if strings.HasPrefix(key, "og:") {
		attr = "property"
	}
	return "<meta " + attr + "=\"" + key + "\" content=\"" + html.EscapeString(value) + "\" />"
}
