package discovery

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

var errInvalidOrigin = errors.New("scenario endpoint must be an HTTP(S) origin")

// ParseHTTPOrigin validates a discovered scenario address before callers append
// an owner route or exchange credentials. It accepts one trailing slash. Never
// echo invalid input, which can contain credentials, in an error.
func ParseHTTPOrigin(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(raw, "?#") || u.RawPath != "" ||
		(u.Path != "" && u.Path != "/") || strings.HasSuffix(u.Host, ":") {
		return nil, errInvalidOrigin
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, errInvalidOrigin
		}
	}
	u.Path = ""
	return u, nil
}
