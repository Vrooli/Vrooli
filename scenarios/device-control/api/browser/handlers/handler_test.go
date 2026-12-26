package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// ============================================================================
// isOriginAllowed Tests
// ============================================================================

func TestIsOriginAllowed_NilHandler(t *testing.T) {
	var h *Handler = nil
	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Origin", "http://example.com")

	if h.isOriginAllowed(req) {
		t.Error("expected isOriginAllowed to return false for nil handler")
	}
}

func TestIsOriginAllowed_EmptyOrigin(t *testing.T) {
	handler, _, _, _, _, _ := createTestHandler()
	handler.wsAllowedOrigins = []string{"http://allowed.com"}

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	// No Origin header set

	if !handler.isOriginAllowed(req) {
		t.Error("expected isOriginAllowed to return true for requests without Origin header")
	}
}

func TestIsOriginAllowed_MatchingOrigin(t *testing.T) {
	handler, _, _, _, _, _ := createTestHandler()
	handler.wsAllowedOrigins = []string{"http://allowed.com", "http://also-allowed.com"}

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Origin", "http://allowed.com")

	if !handler.isOriginAllowed(req) {
		t.Error("expected isOriginAllowed to return true for matching origin")
	}
}

func TestIsOriginAllowed_CaseInsensitiveMatch(t *testing.T) {
	handler, _, _, _, _, _ := createTestHandler()
	handler.wsAllowedOrigins = []string{"http://ALLOWED.com"}

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Origin", "http://allowed.com")

	if !handler.isOriginAllowed(req) {
		t.Error("expected isOriginAllowed to match case-insensitively")
	}
}

func TestIsOriginAllowed_NonMatchingOrigin(t *testing.T) {
	handler, _, _, _, _, _ := createTestHandler()
	handler.wsAllowedOrigins = []string{"http://allowed.com"}

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Origin", "http://not-allowed.com")

	if handler.isOriginAllowed(req) {
		t.Error("expected isOriginAllowed to return false for non-matching origin")
	}
}

func TestIsOriginAllowed_WhitespaceOrigin(t *testing.T) {
	handler, _, _, _, _, _ := createTestHandler()
	handler.wsAllowedOrigins = []string{"http://allowed.com"}

	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	req.Header.Set("Origin", "   ") // Only whitespace

	// Trimmed whitespace becomes empty string, should be allowed
	if !handler.isOriginAllowed(req) {
		t.Error("expected isOriginAllowed to return true for whitespace-only origin")
	}
}

// ============================================================================
// GetPerfRegistry Tests
// ============================================================================

func TestGetPerfRegistry_ReturnsNilWhenNotSet(t *testing.T) {
	handler := &Handler{
		perfRegistry: nil,
	}

	result := handler.GetPerfRegistry()

	if result != nil {
		t.Error("expected GetPerfRegistry to return nil when not set")
	}
}
