package authn

import (
	"net"
	"net/http"
	"slices"
	"strings"
)

// FromThisComputer reports whether a request was made on this computer itself.
// One that came in from elsewhere, also through an app's interface server or a
// tunnel, carries the outside address and is not. It says where a request
// comes from, never who made it: every program here, agents too, looks alike.
func FromThisComputer(r *http.Request) bool {
	if r == nil || len(r.Header.Values("Forwarded")) != 0 {
		return false
	}
	addresses := []string{r.RemoteAddr, r.Host}
	for _, header := range []string{"X-Forwarded-Host", "X-Forwarded-For", "X-Real-Ip", "Cf-Connecting-Ip"} {
		for _, value := range r.Header.Values(header) {
			addresses = append(addresses, strings.Split(value, ",")...)
		}
	}
	return !slices.ContainsFunc(addresses, func(address string) bool { return !loopbackAddress(address) })
}

func loopbackAddress(address string) bool {
	host := strings.TrimSpace(address)
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// HasExplicitCredentials reports a caller-supplied proof, including an empty
// or invalid one. Trusted-device apps must let the verifier decide that request
// instead of substituting their anonymous local owner. An ambient browser
// cookie is not an explicit proof. Always honor a verified identity separately.
func HasExplicitCredentials(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, name := range []string{"Authorization", "Cf-Access-Jwt-Assertion", "X-Vrooli-Local-Session", "X-Vrooli-Local-HTTP-Role"} {
		if len(r.Header.Values(name)) > 0 {
			return true
		}
	}
	return false
}
