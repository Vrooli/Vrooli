package main

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"seo-optimizer-api/internal/capture"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type auditDocument struct {
	links   []capture.Link
	h1      string
	ogImage string
	ids     map[string]int

	html          bool
	contentType   string
	meta          MetaTags
	canonicals    []string
	robotsMeta    []string
	viewport      bool
	headings      []string
	visibleText   []string
	internalLinks int
	externalLinks int
	images        int
	imagesWithAlt int
}

func readAuditDocument(response *http.Response, body []byte) (auditDocument, error) {
	contentType := response.Header.Get("Content-Type")
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	mediaType, _, _ := mime.ParseMediaType(contentType)
	document := auditDocument{contentType: mediaType}
	if mediaType != "text/html" && mediaType != "application/xhtml+xml" {
		return document, nil
	}
	reader, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		return document, err
	}
	root, err := html.Parse(reader)
	if err != nil {
		return document, err
	}

	document.html = true
	document.ids = map[string]int{}
	base := response.Request.URL
	for node := range root.Descendants() {
		if node.Type == html.ElementNode && node.Data == "base" && hasAttribute(node, "href") {
			if ref, err := base.Parse(strings.TrimSpace(attribute(node, "href"))); err == nil && ref.Host != "" {
				base = ref
			}
			break
		}
	}
	document.visit(root, response.Request.URL, base, false, false)
	for i := range document.links {
		link := &document.links[i]
		if !strings.HasPrefix(link.Href, "#") {
			continue
		}
		expected, err := response.Request.URL.Parse(link.Href)
		switch {
		case err != nil || expected.Fragment == "":
			link.Detail = "No explicit section target"
		case expected.String() != link.Resolved:
			link.Status = "fail"
			link.Detail = "The document base sends this section link to a different page or query."
		case document.ids[expected.Fragment] == 0:
			link.Detail = "No target in the response. Check the rendered page."
		case document.ids[expected.Fragment] > 1:
			link.Status = "fail"
			link.Detail = "Several sections use this ID."
		default:
			link.Detail = "Section present in the source. Visitor interaction is unverified."
		}
	}
	document.meta.TitleLength = utf8.RuneCountInString(document.meta.Title)
	document.meta.DescLength = utf8.RuneCountInString(document.meta.Description)
	return document, nil
}

func (document *auditDocument) visit(node *html.Node, page, base *url.URL, inHead, inBody bool) {
	if node.Type == html.TextNode && inBody {
		if value := strings.TrimSpace(node.Data); value != "" {
			document.visibleText = append(document.visibleText, value)
		}
	}
	if node.Type == html.ElementNode {
		if node.Data == "script" || node.Data == "style" || node.Data == "template" || node.Data == "noscript" ||
			hasAttribute(node, "hidden") {
			return
		}
		inHead = inHead || node.Data == "head"
		inBody = inBody || node.Data == "body"
		if inHead {
			document.readHead(node, base)
		}
		if inBody {
			document.readBody(node, page, base)
		}
	}
	for child := range node.ChildNodes() {
		document.visit(child, page, base, inHead, inBody)
	}
}

func (document *auditDocument) readHead(node *html.Node, base *url.URL) {
	switch node.Data {
	case "title":
		if document.meta.Title == "" {
			document.meta.Title = nodeText(node)
		}
	case "meta":
		content := strings.TrimSpace(attribute(node, "content"))
		if strings.EqualFold(attribute(node, "property"), "og:image") && document.ogImage == "" && content != "" {
			if u, e := base.Parse(content); e == nil && isHTTPURL(u) {
				document.ogImage = u.String()
			}
		}
		switch strings.ToLower(strings.TrimSpace(attribute(node, "name"))) {
		case "description":
			if document.meta.Description == "" {
				document.meta.Description = content
			}
		case "keywords":
			if document.meta.Keywords == "" {
				document.meta.Keywords = content
			}
		case "viewport":
			document.viewport = document.viewport || content != ""
		case "robots", "googlebot", "bingbot":
			if content != "" {
				document.robotsMeta = append(document.robotsMeta, strings.ToLower(attribute(node, "name"))+": "+content)
			}
		}
	case "link":
		for _, relation := range strings.Fields(strings.ToLower(attribute(node, "rel"))) {
			if relation != "canonical" {
				continue
			}
			href := strings.TrimSpace(attribute(node, "href"))
			if ref, err := base.Parse(href); href != "" && err == nil && isHTTPURL(ref) {
				document.canonicals = append(document.canonicals, ref.String())
			} else {
				document.canonicals = append(document.canonicals, "")
			}
			break
		}
	}
}

func (document *auditDocument) readBody(node *html.Node, page, base *url.URL) {
	if id := attribute(node, "id"); id != "" {
		document.ids[id]++
	}
	switch node.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		if node.Data == "h1" && document.h1 == "" {
			document.h1 = nodeText(node)
		}
		document.headings = append(document.headings, fmt.Sprintf("%s: %s", strings.ToUpper(node.Data), nodeText(node)))
	case "img":
		document.images++
		if hasAttribute(node, "alt") {
			document.imagesWithAlt++
		}
	case "a":
		href := strings.TrimSpace(attribute(node, "href"))
		if href == "" {
			return
		}
		if ref, err := base.Parse(href); err == nil && isHTTPURL(ref) {
			if len(document.links) < 128 && len(href) <= 2048 && len(ref.String()) <= 4096 {
				name := strings.TrimSpace(attribute(node, "aria-label"))
				if name == "" {
					name = nodeText(node)
				}
				if name == "" {
					for child := range node.Descendants() {
						if child.Type == html.ElementNode && child.Data == "img" {
							name = attribute(child, "alt")
							break
						}
					}
				}
				if utf8.RuneCountInString(name) > 180 {
					name = string([]rune(name)[:180])
				}
				document.links = append(document.links, capture.Link{Label: name, Href: href, Base: base.String(), Resolved: ref.String(), Status: "unknown", Detail: "Destination has not been exercised."})
			}
			if strings.EqualFold(ref.Host, page.Host) {
				document.internalLinks++
			} else {
				document.externalLinks++
			}
		}
	}
}

func isHTTPURL(ref *url.URL) bool {
	return (ref.Scheme == "https" || ref.Scheme == "http") && ref.Hostname() != "" && ref.User == nil
}

func attribute(node *html.Node, key string) string {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func hasAttribute(node *html.Node, key string) bool {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return true
		}
	}
	return false
}

func nodeText(node *html.Node) string {
	var value strings.Builder
	for child := range node.Descendants() {
		if child.Type == html.TextNode {
			value.WriteString(child.Data)
		}
	}
	return strings.Join(strings.Fields(value.String()), " ")
}
