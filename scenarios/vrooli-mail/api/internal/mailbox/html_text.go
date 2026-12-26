package mailbox

import (
	"errors"
	"io"
	"mime"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	htmltoken "golang.org/x/net/html"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailtext"
)

// HTMLTextFallback extracts a bounded text-only reading aid from captured HTML.
// It never executes markup or accesses remote resources. It is a lossy view,
// not source evidence or a substitute for the original MIME part.
func HTMLTextFallback(root *gmail.MessagePart) (string, bool) {
	visited := 0
	var find func(*gmail.MessagePart, int) (string, bool)
	find = func(part *gmail.MessagePart, depth int) (string, bool) {
		if part == nil || depth > 50 || visited >= 1000 {
			return "", false
		}
		visited++
		if excludedBodyPart(part) {
			return "", false
		}
		kind, _, err := mime.ParseMediaType(part.MimeType)
		if err == nil && strings.EqualFold(kind, "text/html") {
			data, ok := mailtext.DecodePart(part, 512<<10, 512<<10, false)
			if !ok {
				return "", false
			}
			return extractHTMLText(data)
		}
		for i := range part.Parts {
			if text, ok := find(&part.Parts[i], depth+1); ok {
				return text, true
			}
		}
		return "", false
	}
	return find(root, 0)
}

func extractHTMLText(source string) (string, bool) {
	z := htmltoken.NewTokenizer(strings.NewReader(source))
	z.SetMaxBuf(512 << 10)
	var out strings.Builder
	appendText := func(value string) {
		remaining := (64 << 10) - out.Len()
		if remaining <= 0 {
			return
		}
		if len(value) > remaining {
			value = value[:remaining]
			for !utf8.ValidString(value) {
				value = value[:len(value)-1]
			}
		}
		out.WriteString(value)
	}
	newline := func() {
		if out.Len() > 0 {
			appendText("\n")
		}
	}
	skipped := 0
	for {
		typeOf := z.Next()
		switch typeOf {
		case htmltoken.ErrorToken:
			if !errors.Is(z.Err(), io.EOF) {
				return "", false
			}
			text := strings.TrimSpace(out.String())
			return text, text != ""
		case htmltoken.StartTagToken, htmltoken.SelfClosingTagToken:
			token := z.Token()
			name := token.Data
			if skipped > 0 {
				if typeOf == htmltoken.StartTagToken && (name == "script" || name == "style" || name == "head" || name == "template" || name == "noscript") {
					skipped++
				}
				continue
			}
			if name == "script" || name == "style" || name == "head" || name == "template" || name == "noscript" {
				if typeOf == htmltoken.StartTagToken {
					skipped++
				}
				continue
			}
			switch name {
			case "br", "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre":
				newline()
			}
			if name == "img" {
				for _, a := range token.Attr {
					if strings.EqualFold(a.Key, "alt") && a.Val != "" {
						appendText("[image: " + a.Val + "]")
					}
				}
			}
			if name == "a" {
				for _, a := range token.Attr {
					if strings.EqualFold(a.Key, "href") && safeLink(a.Val) {
						appendText("[link: " + a.Val + "] ")
					}
				}
			}
		case htmltoken.EndTagToken:
			name := z.Token().Data
			if skipped > 0 {
				if name == "script" || name == "style" || name == "head" || name == "template" || name == "noscript" {
					skipped--
				}
				continue
			}
			switch name {
			case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "pre":
				newline()
			}
		case htmltoken.TextToken:
			if skipped == 0 {
				appendText(z.Token().Data)
			}
		}
	}
}

func safeLink(value string) bool {
	if len(value) == 0 || len(value) > 2048 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return false
	}
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != ""
	default:
		return false
	}
}
