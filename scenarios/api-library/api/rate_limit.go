package main

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimiter manages API rate limiting
type RateLimiter struct {
	mu      sync.RWMutex
	clients map[string]*ClientRateInfo
}

// ClientRateInfo tracks rate limit info for a client
type ClientRateInfo struct {
	Requests []time.Time
	LastSeen time.Time
	Window   time.Duration
}

// NewRateLimiter creates a new rate limiter
func NewRateLimiter() *RateLimiter {
	rl := &RateLimiter{
		clients: make(map[string]*ClientRateInfo),
	}

	// Start cleanup goroutine to remove old entries
	go rl.cleanup()

	return rl
}

// cleanup removes old client entries periodically
func (rl *RateLimiter) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		rl.mu.Lock()
		now := time.Now()
		for clientID, info := range rl.clients {
			if now.Sub(info.LastSeen) > info.Window {
				delete(rl.clients, clientID)
			}
		}
		rl.mu.Unlock()
	}
}

// Allow checks if a request is allowed for the given client
func (rl *RateLimiter) Allow(clientID string, bucketSize int, window time.Duration) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	// Get or create client info
	info, exists := rl.clients[clientID]
	if !exists {
		info = &ClientRateInfo{
			Requests: make([]time.Time, 0, bucketSize),
			LastSeen: now,

			Window: window,
		}
		rl.clients[clientID] = info
	}

	// Remove old requests outside the window
	cutoff := now.Add(-window)
	validRequests := info.Requests[:0]
	for _, reqTime := range info.Requests {
		if reqTime.After(cutoff) {
			validRequests = append(validRequests, reqTime)
		}
	}
	info.Requests = validRequests

	// Check if we can allow this request
	if len(info.Requests) >= bucketSize {
		return false
	}

	// Add the current request
	info.LastSeen = now
	info.Requests = append(info.Requests, now)
	return true
}

// Bucket by transport peer. Caller-supplied headers are neither authenticated
// identities nor safe values to retain in the client map.
func getClientID(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// rateLimitMiddleware applies rate limiting to requests
func rateLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip rate limiting for health endpoints
		if strings.HasSuffix(r.URL.Path, "/health") {
			next.ServeHTTP(w, r)
			return
		}

		clientID := getClientID(r)

		// Different rate limits for different operations
		var bucketSize int
		var window time.Duration

		switch {
		case strings.Contains(r.URL.Path, "/search"):
			// Search endpoints: 100 requests per minute
			bucketSize = 100
			window = 1 * time.Minute
		case r.Method == "POST" || r.Method == "PUT" || r.Method == "DELETE":
			// Write operations: 30 requests per minute
			bucketSize = 30
			window = 1 * time.Minute
		default:
			// Read operations: 300 requests per minute
			bucketSize = 300
			window = 1 * time.Minute
		}

		// Check rate limit
		if !rateLimiter.Allow(clientID+"|"+strconv.Itoa(bucketSize), bucketSize, window) {
			// Add rate limit headers
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(bucketSize))
			w.Header().Set("X-RateLimit-Window", window.String())
			w.Header().Set("X-RateLimit-Retry-After", window.String())

			http.Error(w, "Rate limit exceeded. Please try again later.", http.StatusTooManyRequests)
			return
		}

		// Add rate limit headers for successful requests
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(bucketSize))
		w.Header().Set("X-RateLimit-Window", window.String())

		next.ServeHTTP(w, r)
	})
}
