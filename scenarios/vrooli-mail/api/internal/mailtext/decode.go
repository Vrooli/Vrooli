// Package mailtext decodes explicitly labelled captured MIME text without guessing.
package mailtext

import (
	"bytes"
	"encoding/base64"
	"mime"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/ianaindex"
	"golang.org/x/text/transform"
	"vrooli-mail/internal/gmail"
)

// DecodePart returns UTF-8 only when the stated charset can be decoded and
// re-encoded to the exact original bytes. Bounds apply before and after decode.
// No charset means UTF-8; no provider attachment is fetched here.
func DecodePart(part *gmail.MessagePart, maxInput, maxOutput int, requireSize bool) (string, bool) {
	if part == nil || maxInput < 0 || maxOutput < 0 || part.Body.AttachmentID != "" || len(part.Body.Data) > base64.URLEncoding.EncodedLen(maxInput) {
		return "", false
	}
	kind, params, err := mime.ParseMediaType(part.MimeType)
	if err != nil {
		return "", false
	}
	// Gmail commonly puts the charset only in the captured Content-Type header.
	// Reject contradictory or duplicate headers instead of guessing a decoder.
	headerSeen := false
	for _, header := range part.Headers {
		if !strings.EqualFold(header.Name, "Content-Type") {
			continue
		}
		if headerSeen {
			return "", false
		}
		headerSeen = true
		headerKind, headerParams, e := mime.ParseMediaType(header.Value)
		if e != nil || !strings.EqualFold(headerKind, kind) {
			return "", false
		}
		if current, ok := params["charset"]; ok && headerParams["charset"] != "" && !strings.EqualFold(current, headerParams["charset"]) {
			return "", false
		}
		if headerParams["charset"] != "" {
			params["charset"] = headerParams["charset"]
		}
	}
	data, err := base64.RawURLEncoding.DecodeString(part.Body.Data)
	if err != nil {
		data, err = base64.URLEncoding.DecodeString(part.Body.Data)
	}
	if err != nil || len(data) > maxInput || part.Body.Size < 0 || ((requireSize || part.Body.Size > 0) && int64(len(data)) != part.Body.Size) {
		return "", false
	}
	return decodeBytes(data, params["charset"], maxOutput)
}

func decodeBytes(data []byte, charset string, maxOutput int) (string, bool) {
	charset = strings.ToLower(strings.TrimSpace(charset))
	if charset == "" || charset == "utf-8" || charset == "utf8" {
		if len(data) > maxOutput || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return "", false
		}
		return string(data), true
	}
	if charset == "us-ascii" || charset == "ascii" {
		if len(data) > maxOutput {
			return "", false
		}
		for _, b := range data {
			if b == 0 || b >= 0x80 {
				return "", false
			}
		}
		return string(data), true
	}
	enc, err := ianaindex.MIME.Encoding(charset)
	if err != nil || enc == nil {
		return "", false
	}
	decoded, _, err := transform.Bytes(enc.NewDecoder(), data)
	if err != nil || len(decoded) > maxOutput || !utf8.Valid(decoded) || bytes.IndexByte(decoded, 0) >= 0 {
		return "", false
	}
	roundTrip, _, err := transform.Bytes(enc.NewEncoder(), decoded)
	if err != nil || !bytes.Equal(roundTrip, data) {
		return "", false
	}
	return string(decoded), true
}
