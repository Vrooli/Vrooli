// Package communication owns the exact outbound content to be reviewed.
package communication

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	htmltoken "golang.org/x/net/html"
)

// Attachment identifies immutable content, not a local file path. The sender
// must rehash the bytes it actually submits and compare the declared digest.
type Attachment struct {
	Filename    string `json:"filename"`
	MediaType   string `json:"media_type"`
	Disposition string `json:"disposition"`
	ContentID   string `json:"content_id"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
}

// Snapshot is the complete set of Mail-controlled inputs that may affect an
// outbound message. Identity and provider capability checks are separate.
// New send-affecting fields require a new version and a digest contract update.
type Snapshot struct {
	AccountID         string       `json:"account_id"`
	ProviderID        string       `json:"provider_id"`
	ProviderAccountID string       `json:"provider_account_id"`
	BindingID         string       `json:"binding_id"`
	Sender            string       `json:"sender"`
	To                []string     `json:"to"`
	Cc                []string     `json:"cc"`
	Bcc               []string     `json:"bcc"`
	Subject           string       `json:"subject"`
	TextBody          string       `json:"text_body"`
	HTMLBody          string       `json:"html_body"`
	ThreadID          string       `json:"thread_id"`
	InReplyTo         string       `json:"in_reply_to"`
	References        []string     `json:"references"`
	Attachments       []Attachment `json:"attachments"`
}

var ErrInvalidSnapshot = errors.New("invalid outbound message snapshot")
var inlineReference = regexp.MustCompile(`(?i)cid:([^\s"'<>\)]+)`)

// InlineReferencesValid rejects unresolved literal Content-ID URLs in the
// exact HTML being reviewed, including CSS-escaped references.
func InlineReferencesValid(body string, ids map[string]bool) bool {
	validURLs := func(value string, css bool) bool {
		if css {
			value = decodeCSSEscapes(value)
		}
		matches := inlineReference.FindAllStringSubmatch(value, -1)
		if len(matches) != strings.Count(strings.ToLower(value), "cid:") {
			return false
		}
		for _, match := range matches {
			id, err := url.PathUnescape(match[1])
			if err != nil || !ids[id] {
				return false
			}
		}
		return true
	}
	validURL := func(value string) bool {
		value = strings.TrimSpace(value)
		if !strings.HasPrefix(strings.ToLower(value), "cid:") {
			return true
		}
		id, err := url.PathUnescape(value[4:])
		return err == nil && ids[id]
	}
	z := htmltoken.NewTokenizer(strings.NewReader(body))
	z.SetMaxBuf(2 << 20)
	inStyle := false
	for {
		switch z.Next() {
		case htmltoken.ErrorToken:
			return errors.Is(z.Err(), io.EOF)
		case htmltoken.StartTagToken, htmltoken.SelfClosingTagToken:
			token := z.Token()
			if token.Data == "style" {
				inStyle = true
			}
			for _, attr := range token.Attr {
				name := strings.ToLower(attr.Key)
				switch name {
				case "style":
					if !validURLs(attr.Val, true) {
						return false
					}
				case "src", "href", "xlink:href", "background", "poster", "data", "action", "formaction", "cite", "longdesc":
					if !validURL(attr.Val) {
						return false
					}
				case "srcset":
					for _, candidate := range strings.FieldsFunc(attr.Val, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' }) {
						if !validURL(candidate) {
							return false
						}
					}
				}
			}
		case htmltoken.TextToken:
			if inStyle && !validURLs(z.Token().Data, true) {
				return false
			}
		case htmltoken.EndTagToken:
			if z.Token().Data == "style" {
				inStyle = false
			}
		}
	}
}

func cleanHeader(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsAny(value, "\r\n\x00")
}

func mailbox(value string) bool {
	if !cleanHeader(value) || strings.TrimSpace(value) == "" {
		return false
	}
	_, err := mail.ParseAddress(value)
	return err == nil
}

// Digest validates and hashes a versioned, unambiguous encoding. It preserves
// order and exact content rather than silently normalizing a reviewed message.
func (s Snapshot) Digest() (string, error) {
	if strings.TrimSpace(s.AccountID) == "" || !cleanHeader(s.AccountID) || strings.TrimSpace(s.ProviderID) == "" || !cleanHeader(s.ProviderID) || strings.TrimSpace(s.ProviderAccountID) == "" || !cleanHeader(s.ProviderAccountID) || strings.TrimSpace(s.BindingID) == "" || !cleanHeader(s.BindingID) || !mailbox(s.Sender) || len(s.To)+len(s.Cc)+len(s.Bcc) == 0 || !cleanHeader(s.Subject) || !cleanHeader(s.ThreadID) || !cleanHeader(s.InReplyTo) || !utf8.ValidString(s.TextBody) || !utf8.ValidString(s.HTMLBody) {
		return "", ErrInvalidSnapshot
	}
	for _, group := range [][]string{s.To, s.Cc, s.Bcc} {
		for _, address := range group {
			if !mailbox(address) {
				return "", ErrInvalidSnapshot
			}
		}
	}
	if len(s.ThreadID) > 256 || len(s.InReplyTo) > 998 || (s.InReplyTo != "" && !messageIDPattern.MatchString(s.InReplyTo)) || len(s.References) > 64 || (s.ThreadID != "" && s.InReplyTo == "") {
		return "", ErrInvalidSnapshot
	}
	for _, reference := range s.References {
		if len(reference) > 998 || !messageIDPattern.MatchString(reference) {
			return "", ErrInvalidSnapshot
		}
	}
	inlineIDs := map[string]bool{}
	for _, a := range s.Attachments {
		if !cleanHeader(a.Filename) || strings.TrimSpace(a.Filename) == "" || strings.ContainsAny(a.Filename, "/\\") || !cleanHeader(a.MediaType) || !cleanHeader(a.ContentID) || a.SizeBytes < 0 || (a.Disposition != "attachment" && a.Disposition != "inline") || len(a.SHA256) != 64 || strings.ToLower(a.SHA256) != a.SHA256 {
			return "", ErrInvalidSnapshot
		}
		if _, err := hex.DecodeString(a.SHA256); err != nil {
			return "", ErrInvalidSnapshot
		}
		if _, _, err := mime.ParseMediaType(a.MediaType); err != nil {
			return "", ErrInvalidSnapshot
		}
		if a.Disposition == "inline" {
			if s.HTMLBody == "" || a.ContentID == "" || !messageIDPattern.MatchString("<"+a.ContentID+">") || inlineIDs[a.ContentID] {
				return "", ErrInvalidSnapshot
			}
			inlineIDs[a.ContentID] = true
		} else if a.ContentID != "" {
			return "", ErrInvalidSnapshot
		}
	}
	if !InlineReferencesValid(s.HTMLBody, inlineIDs) {
		return "", ErrInvalidSnapshot
	}
	encoded, err := json.Marshal(struct {
		Version  string   `json:"version"`
		Snapshot Snapshot `json:"snapshot"`
	}{Version: "mail-send-v2", Snapshot: s})
	if err != nil {
		return "", ErrInvalidSnapshot
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}
