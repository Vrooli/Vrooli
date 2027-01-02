package provider

import (
	"context"
	"net/http"
	"time"
)

// Conn is what every adapter needs from the program it runs in: where to send
// its calls, how to reach the network, how to read its key and what time it is.
// One type, so a new adapter declares its own wire format and nothing else.
type Conn struct {
	// BaseURL is empty for the provider's own address. Any other address is a
	// pretend provider on this computer.
	BaseURL    string
	HTTPClient *http.Client
	Token      func(context.Context) (string, error)
	Now        func() time.Time
}

// Time is the adapter's clock, or the real one.
func (c Conn) Time() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// API builds the request surface for one provider. explain reads that
// provider's own error format; fallback is the provider's published address.
func (c Conn) API(name, fallback string, explain func(status int, body []byte) Reason) API {
	base := c.BaseURL
	if base == "" {
		base = fallback
	}
	return API{Name: name, BaseURL: base, HTTPClient: c.HTTPClient, Token: c.Token, Explain: explain}
}
