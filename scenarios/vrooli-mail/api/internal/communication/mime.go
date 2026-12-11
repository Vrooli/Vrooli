package communication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"
)

const maxMessageAttachmentBytes int64 = 64 << 20

var ErrMessageConstruction = errors.New("outbound message could not be constructed from reviewed content")
var messageIDPattern = regexp.MustCompile(`^<[A-Za-z0-9.!#$%&'*+\-/=?^_\x60{|}~]+@[A-Za-z0-9.-]+>$`)

func ValidMessageID(value string) bool { return messageIDPattern.MatchString(value) }

// AttachmentSource must resolve content in the authorized account's storage.
// The builder independently verifies its size and digest before use.
type AttachmentSource interface {
	OpenAttachment(context.Context, int, Attachment) (io.ReadCloser, error)
}

// BuildMIME produces a stable RFC 5322/MIME representation of a snapshot.
// It neither grants authority nor submits a message. messageID must be created
// once per durable send command and reused during reconciliation. Bcc is kept
// in the provider submission so the provider can route those recipients.
func BuildMIME(ctx context.Context, s Snapshot, messageID string, source AttachmentSource) ([]byte, error) {
	digest, err := s.Digest()
	if err != nil || !messageIDPattern.MatchString(messageID) {
		return nil, ErrMessageConstruction
	}
	if s.InReplyTo != "" && !messageIDPattern.MatchString(s.InReplyTo) {
		return nil, ErrMessageConstruction
	}
	for _, ref := range s.References {
		if !messageIDPattern.MatchString(ref) {
			return nil, ErrMessageConstruction
		}
	}
	if len(s.Attachments) > 0 && source == nil {
		return nil, ErrMessageConstruction
	}
	var total int64
	parts := make([][]byte, len(s.Attachments))
	inlineIDs := make(map[string]bool)
	for i, a := range s.Attachments {
		if a.SizeBytes > maxMessageAttachmentBytes-total {
			return nil, ErrMessageConstruction
		}
		total += a.SizeBytes
		if a.Disposition == "inline" && (s.HTMLBody == "" || a.ContentID == "" || !messageIDPattern.MatchString("<"+a.ContentID+">") || inlineIDs[a.ContentID]) {
			return nil, ErrMessageConstruction
		}
		if a.Disposition == "attachment" && a.ContentID != "" {
			return nil, ErrMessageConstruction
		}
		if a.Disposition == "inline" {
			inlineIDs[a.ContentID] = true
		}
		reader, e := source.OpenAttachment(ctx, i, a)
		if e != nil || reader == nil {
			return nil, ErrMessageConstruction
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, a.SizeBytes+1))
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil || int64(len(data)) != a.SizeBytes {
			return nil, ErrMessageConstruction
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != a.SHA256 {
			return nil, ErrMessageConstruction
		}
		parts[i] = data
	}
	boundarySeed := sha256.Sum256([]byte(digest + "\x00" + messageID))
	boundary := "vrooli-" + hex.EncodeToString(boundarySeed[:16])
	var body bytes.Buffer
	top := multipart.NewWriter(&body)
	if top.SetBoundary(boundary) != nil {
		return nil, ErrMessageConstruction
	}
	if len(parts) > 0 {
		if err := writeBody(top, s, boundary+"-alt", parts); err != nil {
			return nil, ErrMessageConstruction
		}
		for i, a := range s.Attachments {
			if a.Disposition == "inline" {
				continue
			}
			if err := writeAttachment(top, a, parts[i]); err != nil {
				return nil, ErrMessageConstruction
			}
		}
	} else if err := writeBody(top, s, boundary+"-alt", parts); err != nil {
		return nil, ErrMessageConstruction
	}
	if top.Close() != nil {
		return nil, ErrMessageConstruction
	}
	from, err := mail.ParseAddress(s.Sender)
	if err != nil {
		return nil, ErrMessageConstruction
	}
	var result bytes.Buffer
	fmt.Fprintf(&result, "From: %s\r\n", from.String())
	for _, group := range []struct {
		name      string
		addresses []string
	}{{"To", s.To}, {"Cc", s.Cc}, {"Bcc", s.Bcc}} {
		if len(group.addresses) == 0 {
			continue
		}
		formatted := make([]string, 0, len(group.addresses))
		for _, raw := range group.addresses {
			address, e := mail.ParseAddress(raw)
			if e != nil {
				return nil, ErrMessageConstruction
			}
			formatted = append(formatted, address.String())
		}
		fmt.Fprintf(&result, "%s: %s\r\n", group.name, strings.Join(formatted, ", "))
	}
	fmt.Fprintf(&result, "Subject: %s\r\nMessage-ID: %s\r\n", mime.QEncoding.Encode("UTF-8", s.Subject), messageID)
	if s.InReplyTo != "" {
		fmt.Fprintf(&result, "In-Reply-To: %s\r\n", s.InReplyTo)
	}
	if len(s.References) > 0 {
		fmt.Fprintf(&result, "References: %s\r\n", strings.Join(s.References, " "))
	}
	contentType := "multipart/alternative"
	if len(parts) > 0 {
		contentType = "multipart/mixed"
	}
	fmt.Fprintf(&result, "MIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n", mime.FormatMediaType(contentType, map[string]string{"boundary": boundary}))
	result.Write(body.Bytes())
	return result.Bytes(), nil
}

func writeAttachment(w *multipart.Writer, a Attachment, data []byte) error {
	h := textproto.MIMEHeader{}
	mediaType, params, _ := mime.ParseMediaType(a.MediaType)
	h.Set("Content-Type", mime.FormatMediaType(mediaType, params))
	h.Set("Content-Disposition", mime.FormatMediaType(a.Disposition, map[string]string{"filename": a.Filename}))
	h.Set("Content-Transfer-Encoding", "base64")
	if a.ContentID != "" {
		h.Set("Content-ID", "<"+a.ContentID+">")
	}
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	return writeBase64(part, data)
}

func writeBody(top *multipart.Writer, s Snapshot, alternativeBoundary string, parts [][]byte) error {
	w := top
	if len(s.Attachments) > 0 {
		h := textproto.MIMEHeader{}
		h.Set("Content-Type", mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": alternativeBoundary}))
		part, err := top.CreatePart(h)
		if err != nil {
			return err
		}
		w = multipart.NewWriter(part)
		if err = w.SetBoundary(alternativeBoundary); err != nil {
			return err
		}
		defer w.Close()
	}
	for _, p := range []struct{ typ, body string }{{"text/plain", s.TextBody}, {"text/html", s.HTMLBody}} {
		if p.typ == "text/html" && p.body == "" {
			continue
		}
		target := w
		var related *multipart.Writer
		if p.typ == "text/html" {
			for _, a := range s.Attachments {
				if a.Disposition != "inline" {
					continue
				}
				h := textproto.MIMEHeader{}
				boundary := alternativeBoundary + "-related"
				h.Set("Content-Type", mime.FormatMediaType("multipart/related", map[string]string{"boundary": boundary}))
				container, err := w.CreatePart(h)
				if err != nil {
					return err
				}
				related = multipart.NewWriter(container)
				if err = related.SetBoundary(boundary); err != nil {
					return err
				}
				target = related
				break
			}
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Type", mime.FormatMediaType(p.typ, map[string]string{"charset": "utf-8"}))
		h.Set("Content-Transfer-Encoding", "base64")
		part, err := target.CreatePart(h)
		if err != nil {
			return err
		}
		if err = writeBase64(part, []byte(p.body)); err != nil {
			return err
		}
		if related != nil {
			for i, a := range s.Attachments {
				if a.Disposition == "inline" {
					if err = writeAttachment(related, a, parts[i]); err != nil {
						return err
					}
				}
			}
			if err = related.Close(); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeBase64(w io.Writer, data []byte) error {
	encoded := base64.StdEncoding.EncodeToString(data)
	for len(encoded) > 0 {
		n := 76
		if len(encoded) < n {
			n = len(encoded)
		}
		if _, err := io.WriteString(w, encoded[:n]+"\r\n"); err != nil {
			return err
		}
		encoded = encoded[n:]
	}
	return nil
}
