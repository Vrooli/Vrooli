package delivery

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/net/html"
)

// Tokenize to leave templates, script bodies and unrelated metadata byte-for-byte intact.
func head(source []byte, name, description string) ([]byte, error) {
	reader := bytes.NewReader(source)
	z := html.NewTokenizer(reader)
	var result bytes.Buffer
	inHead := false
	skipUntil := ""
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return nil, errors.New("ui/index.html needs a complete head element")
		}
		raw := bytes.Clone(z.Raw())
		tok := z.Token()
		if kind == html.StartTagToken && tok.Data == "head" {
			inHead = true
		}
		if !inHead {
			result.Write(raw)
			continue
		}
		if kind == html.EndTagToken && tok.Data == "head" {
			result.Truncate(len(bytes.TrimRight(result.Bytes(), " \t\r\n")))
			result.WriteByte(10)
			result.WriteString(metadata(html.EscapeString(name), html.EscapeString(description)))
			result.Write(raw)
			result.Write(z.Buffered())
			result.ReadFrom(reader)
			return result.Bytes(), nil
		}
		if keepToken(tok, &skipUntil) {
			result.Write(raw)
		}
	}
}

// A title or managed script owns all tokens through its closing tag.
func keepToken(tok html.Token, skipUntil *string) bool {
	if *skipUntil != "" {
		if tok.Type == html.EndTagToken && tok.Data == *skipUntil {
			*skipUntil = ""
		}
		return false
	}
	switch tok.Type {
	case html.StartTagToken:
		if tok.Data == "title" || tok.Data == "script" && managed(tok) {
			*skipUntil = tok.Data
			return false
		}
		return !managed(tok)
	case html.SelfClosingTagToken:
		return !managed(tok)
	case html.CommentToken:
		return !strings.HasPrefix(strings.TrimSpace(tok.Data), "brand-manager:icons:")
	}
	return true
}

func managed(t html.Token) bool {
	for _, a := range t.Attr {
		value := strings.ToLower(strings.TrimSpace(a.Val))
		if managedAttribute(t.Data, a.Key, value) {
			return true
		}
	}
	return false
}

func managedAttribute(element, key, value string) bool {
	switch element {
	case "script":
		return key == "src" && value == "public/brand-tab.js"
	case "link":
		return key == "rel" && iconRelation(value)
	case "meta":
		return (key == "property" || key == "name") && brandMeta(value)
	}
	return false
}

func iconRelation(value string) bool {
	switch value {
	case "icon", "shortcut icon", "apple-touch-icon", "apple-touch-icon-precomposed", "manifest":
		return true
	}
	return false
}

func brandMeta(value string) bool {
	switch value {
	case "mobile-web-app-capable", "apple-mobile-web-app-capable", "description", "application-name", "apple-mobile-web-app-title", "og:site_name", "og:title", "og:description", "og:image", "og:image:width", "og:image:height", "twitter:title", "twitter:description", "twitter:image", "twitter:card":
		return true
	}
	return false
}

func metadata(name, desc string) string {
	return fmt.Sprintf(`    <title>%[1]s</title>
    <meta name="mobile-web-app-capable" content="yes" />
    <meta name="apple-mobile-web-app-capable" content="yes" />
    <meta name="application-name" content="%[1]s" />
    <meta name="apple-mobile-web-app-title" content="%[1]s" />
    <meta name="description" content="%[2]s" />
    <meta property="og:title" content="%[1]s" />
    <meta property="og:site_name" content="%[1]s" />
    <meta property="og:description" content="%[2]s" />
    <meta property="og:image" content="/public/og-image.png" />
    <meta property="og:image:width" content="1200" />
    <meta property="og:image:height" content="630" />
    <meta name="twitter:card" content="summary_large_image" />
    <meta name="twitter:title" content="%[1]s" />
    <meta name="twitter:description" content="%[2]s" />
    <meta name="twitter:image" content="/public/og-image.png" />
    <link rel="icon" type="image/png" sizes="32x32" href="public/favicon-32.png" data-dark-icon="public/favicon-dark.png" />
    <script src="public/brand-tab.js"></script>
    <link rel="apple-touch-icon" sizes="180x180" href="public/apple-touch-icon.png" />
    <link rel="manifest" href="public/site.webmanifest" crossorigin="use-credentials" />
  `, name, desc)
}
