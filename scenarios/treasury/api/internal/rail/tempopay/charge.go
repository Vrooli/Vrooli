package tempopay

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const OUSD = "0x20c0000000000000000000006a37da5c996874be"

var param = regexp.MustCompile(`^([A-Za-z0-9_-]+)="([^"\\]*)"(?:,\s*|$)`)

func SelectCharge(h http.Header, now time.Time, realm, amount, recipient string) string {
	for _, line := range h.Values("WWW-Authenticate") {
		for _, part := range strings.Split(line, ", Payment ") {
			raw := strings.TrimPrefix(part, "Payment ")
			fields := map[string]string{}
			for rest := raw; rest != ""; {
				m := param.FindStringSubmatch(rest)
				if m == nil {
					return ""
				}
				if _, dup := fields[m[1]]; dup {
					return ""
				}
				fields[m[1]] = m[2]
				rest = rest[len(m[0]):]
			}
			if fields["method"] != "tempo" || fields["intent"] != "charge" || fields["realm"] != realm || fields["id"] == "" {
				continue
			}
			expires, err := time.Parse(time.RFC3339, fields["expires"])
			if err != nil || !expires.After(now.Add(15*time.Second)) {
				continue
			}
			b, err := base64.RawURLEncoding.DecodeString(fields["request"])
			var r struct {
				Currency, Amount, Recipient string
				MethodDetails               struct {
					ChainID                       int
					FeePayer, MachineTokenEnabled bool
				}
			}
			if err != nil {
				continue
			}
			dec := json.NewDecoder(bytes.NewReader(b))
			if recipient != "" {
				dec.DisallowUnknownFields()
			}
			if dec.Decode(&r) != nil || dec.Decode(new(any)) != io.EOF {
				continue
			}
			if recipient != "" && (!strings.EqualFold(r.Recipient, recipient) || !r.MethodDetails.FeePayer) {
				continue
			}
			if r.MethodDetails.ChainID == 4217 && strings.EqualFold(r.Currency, OUSD) && r.Amount == amount {
				return "Payment " + raw
			}
		}
	}
	return ""
}
