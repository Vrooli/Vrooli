package virtualapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/url"
	"sort"
	"strings"
)

func validMethod(m string) bool {
	switch m {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		return true
	}
	return false
}

func canonicalHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if strings.HasSuffix(h, ":443") {
		return strings.TrimSuffix(h, ":443")
	}
	return h
}

func canonicalQuery(raw string) (string, error) {
	if len(raw) > maxQueryBytes {
		return "", errors.New("query exceeds byte limit")
	}
	if raw == "" {
		return "", nil
	}
	values, err := url.ParseQuery(raw)
	pairs := 0
	for _, items := range values {
		pairs += len(items)
	}
	if err != nil || pairs > maxQueryPairs {
		return "", errors.New("query is malformed or has too many keys")
	}
	for key, items := range values {
		if key == "" || unsafeQueryText(key) || !asciiQueryText(key) {
			return "", errors.New("query contains unsafe key")
		}
		if credentialLikeQueryKey(key) {
			return "", errors.New("query key resembles a credential")
		}
		for _, item := range items {
			if unsafeQueryText(item) || !asciiQueryText(item) || credentialLikeQueryValue(item) {
				return "", errors.New("query value is unsafe or credential-like")
			}
		}
		sort.Strings(items)
		values[key] = items
	}
	return values.Encode(), nil
}

func asciiQueryText(s string) bool {
	for _, r := range s {
		if r < 0x20 || r > 0x7e || r == '*' || r == '~' {
			return false
		}
	}
	return true
}

func credentialLikeQueryKey(key string) bool {
	lower := strings.ToLower(key)
	for _, marker := range []string{"token", "secret", "password", "authorization", "credential", "api_key", "api-key", "apikey"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func unsafeQueryText(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func credentialLikeQueryValue(s string) bool {
	lower := strings.ToLower(s)
	return strings.Contains(lower, "bearer ") || strings.HasPrefix(lower, "sk-") || strings.Contains(lower, "@gmail.") || strings.Contains(lower, "@outlook.") || strings.Contains(lower, "@yahoo.")
}

func serial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		panic(err)
	}
	return n
}

func profileHash(c Contract) string {
	c.Hosts = append([]string(nil), c.Hosts...)
	for i := range c.Hosts {
		c.Hosts[i] = strings.ToLower(strings.TrimSpace(c.Hosts[i]))
	}
	sort.Strings(c.Hosts)
	c.Routes = append([]Route(nil), c.Routes...)
	for i := range c.Routes {
		r := &c.Routes[i]
		r.Host = strings.ToLower(strings.TrimSpace(r.Host))
		r.Method = strings.ToUpper(strings.TrimSpace(r.Method))
		r.Path = strings.TrimSpace(r.Path)
		r.Query, _ = canonicalQuery(r.Query)
	}
	sort.Slice(c.Routes, func(i, j int) bool {
		a, b := c.Routes[i], c.Routes[j]
		if a.Host != b.Host {
			return a.Host < b.Host
		}
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Query < b.Query
	})
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
