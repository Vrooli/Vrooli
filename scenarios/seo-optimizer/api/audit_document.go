package main

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type auditDocument struct {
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
	base := response.Request.URL
	for node := range root.Descendants() {
		if node.Type == html.ElementNode && node.Data == "base" && node.Parent.Data == "head" {
			if ref, err := base.Parse(attribute(node, "href")); err == nil && ref.Host != "" {
				base = ref
			}
			break
		}
	}
	document.visit(root, response.Request.URL, base, false, false)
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
	switch node.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		document.headings = append(document.headings, fmt.Sprintf("%s: %s", strings.ToUpper(node.Data), nodeText(node)))
	case "img":
		document.images++
		if hasAttribute(node, "alt") {
			document.imagesWithAlt++
		}
	case "a":
		href := strings.TrimSpace(attribute(node, "href"))
		if href == "" || strings.HasPrefix(href, "#") {
			return
		}
		if ref, err := base.Parse(href); err == nil && isHTTPURL(ref) {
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
