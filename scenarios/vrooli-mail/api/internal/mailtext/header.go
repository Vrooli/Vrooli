package mailtext

import (
	"errors"
	"io"
	"mime"
	"net/mail"
	"strings"
	"unicode/utf8"
)

// DecodeHeader decodes RFC 2047 words without guessing unknown encodings or
// allowing a decoded word to introduce header delimiters. The source remains
// available separately in the captured MIME headers.
func headerDecoder() *mime.WordDecoder {
	return &mime.WordDecoder{CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
		data, err := io.ReadAll(io.LimitReader(input, 8193))
		if err != nil || len(data) > 8192 {
			return nil, errors.New("encoded header unavailable")
		}
		decoded, ok := decodeBytes(data, charset, 8192)
		if !ok {
			return nil, errors.New("encoded header unavailable")
		}
		return strings.NewReader(decoded), nil
	}}
}

func DecodeHeader(value string) (string, bool) {
	if len(value) > 8192 || !utf8.ValidString(value) || strings.ContainsAny(value, "\x00\r\n") {
		return "", false
	}
	decoder := headerDecoder()
	decoded, err := decoder.DecodeHeader(value)
	if err != nil || len(decoded) > 8192 || !utf8.ValidString(decoded) || strings.ContainsAny(decoded, "\x00\r\n") || (strings.ContainsRune(decoded, '\ufffd') && !strings.ContainsRune(value, '\ufffd')) {
		return "", false
	}
	return decoded, true
}

// ParseAddressList lets net/mail parse address syntax before decoding display
// names, so an encoded comma cannot become a new recipient.
func ParseAddressList(value string) ([]*mail.Address, bool) {
	if len(value) > 8192 || !utf8.ValidString(value) || strings.ContainsAny(value, "\x00\r\n") {
		return nil, false
	}
	parser := mail.AddressParser{WordDecoder: headerDecoder()}
	addresses, err := parser.ParseList(value)
	if err != nil {
		return nil, false
	}
	for _, address := range addresses {
		if address == nil || !utf8.ValidString(address.Name) || strings.ContainsAny(address.Name, "\x00\r\n") || (strings.ContainsRune(address.Name, '\ufffd') && !strings.ContainsRune(value, '\ufffd')) {
			return nil, false
		}
	}
	return addresses, true
}
