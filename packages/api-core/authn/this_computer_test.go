package authn

import (
	"net/http/httptest"
	"testing"
)

func TestFromThisComputer(t *testing.T) {
	for name, c := range map[string]struct {
		remote, host, header, value string
		want                        bool
	}{
		"a program here":          {remote: "127.0.0.1:5000", host: "127.0.0.1:8080", want: true},
		"a browser here":          {remote: "[::1]:5000", host: "localhost:3000", header: "X-Forwarded-For", value: "127.0.0.1", want: true},
		"another computer":        {remote: "192.168.1.9:5000", host: "192.168.1.2:8080"},
		"a phone through a proxy": {remote: "127.0.0.1:5000", host: "127.0.0.1:8080", header: "X-Forwarded-For", value: "192.168.1.9, 127.0.0.1"},
		"a tunnel":                {remote: "127.0.0.1:5000", host: "apps.example.com"},
		"a tunnel's caller":       {remote: "127.0.0.1:5000", host: "127.0.0.1:8080", header: "Cf-Connecting-Ip", value: "203.0.113.4"},
		"a rebound name":          {remote: "127.0.0.1:5000", host: "evil.example:8080"},
		"an unread header":        {remote: "127.0.0.1:5000", host: "127.0.0.1:8080", header: "Forwarded", value: "for=127.0.0.1"},
		"no address":              {host: "127.0.0.1:8080"},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr, r.Host = c.remote, c.host
		if c.header != "" {
			r.Header.Set(c.header, c.value)
		}
		if got := FromThisComputer(r); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
	}
}
