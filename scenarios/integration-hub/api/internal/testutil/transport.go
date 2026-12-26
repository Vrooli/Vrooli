// Package testutil supplies isolated provider fixtures for Hub tests.
package testutil

import "net/http"

// RoundTripFunc replaces an upstream transport without opening a socket.
type RoundTripFunc func(*http.Request) (*http.Response, error)

func (f RoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
