// Package communication owns the exact outbound content to be reviewed.
package communication

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/mail"
	"strings"
	"unicode/utf8"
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
	for _, reference := range s.References {
		if !cleanHeader(reference) || strings.TrimSpace(reference) == "" {
			return "", ErrInvalidSnapshot
		}
	}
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
