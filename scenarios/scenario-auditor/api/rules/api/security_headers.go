package api

import (
	"regexp"
	"strings"
)

/*
Rule: Security Headers
Description: Ensures API responses include proper security headers
Reason: Missing security headers can expose applications to various attacks
Category: api
Severity: high
Standard: OWASP
Targets: api

<test-case id="same-origin-default-no-cors" should-fail="false">
  <description>Same-origin API with baseline security headers and opt-in CORS absent</description>
  <input language="go"><![CDATA[
func HandleRequest(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("X-Content-Type-Options", "nosniff")
    w.Header().Set("X-Frame-Options", "DENY")
    w.Header().Set("X-XSS-Protection", "0")
    w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
    json.NewEncoder(w).Encode(data)
}
]]></input>
</test-case>

<test-case id="proper-cors-setup" should-fail="false">
  <description>Correctly configured opt-in CORS and security headers</description>
  <input language="go"><![CDATA[
func HandleRequest(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Access-Control-Allow-Origin", "https://trusted.com")
    w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
    w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
    w.Header().Set("X-Content-Type-Options", "nosniff")
    w.Header().Set("X-Frame-Options", "DENY")
    w.Header().Set("X-XSS-Protection", "1; mode=block")
    w.Header().Set("Strict-Transport-Security", "max-age=31536000")
    json.NewEncoder(w).Encode(data)
}
]]></input>
</test-case>

<test-case id="wildcard-cors-insecure" should-fail="true">
  <description>Insecure wildcard CORS configuration</description>
  <input language="go"><![CDATA[
func HandleRequest(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("Access-Control-Allow-Origin", "*")
    w.Header().Set("Access-Control-Allow-Credentials", "true")
    json.NewEncoder(w).Encode(data)
}
]]></input>
  <expected-violations>2</expected-violations>
  <expected-message>Insecure CORS configuration</expected-message>
</test-case>

<test-case id="wildcard-cors-insecure-middleware" should-fail="true">
  <description>Header-only CORS middleware delegating to next still reports wildcard credentials</description>
  <input language="go"><![CDATA[
func SecurityHeaders(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("X-Content-Type-Options", "nosniff")
        w.Header().Set("X-Frame-Options", "DENY")
        w.Header().Set("X-XSS-Protection", "0")
        w.Header().Set("Strict-Transport-Security", "max-age=31536000")
        next.ServeHTTP(w, r)
    })
}

func CORS(next http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Access-Control-Allow-Origin", "*")
        w.Header().Set("Access-Control-Allow-Credentials", "true")
        next.ServeHTTP(w, r)
    })
}
]]></input>
  <expected-violations>1</expected-violations>
  <expected-message>Insecure CORS configuration</expected-message>
</test-case>

<test-case id="missing-security-headers" should-fail="true">
  <description>Missing security headers like X-Frame-Options</description>
  <input language="go"><![CDATA[
func SecureEndpoint(w http.ResponseWriter, r *http.Request) {
    // Same-origin default, missing security headers
    w.Write([]byte("response"))
}
]]></input>
  <expected-violations>1</expected-violations>
  <expected-message>Missing security headers</expected-message>
</test-case>

<test-case id="complete-security-headers" should-fail="false">
  <description>Complete set of security headers</description>
  <input language="go"><![CDATA[
func SecureEndpoint(w http.ResponseWriter, r *http.Request) {
    w.Header().Set("X-Content-Type-Options", "nosniff")
    w.Header().Set("X-Frame-Options", "DENY")
    w.Header().Set("X-XSS-Protection", "1; mode=block")
    w.Header().Set("Strict-Transport-Security", "max-age=31536000")
    w.Write([]byte("response"))
}
]]></input>
</test-case>
*/

type SecurityHeadersRule struct{}

var (
	securityHeaderWildcardCORS  = regexp.MustCompile(`w\.Header\(\)\.Set\(["']Access-Control-Allow-Origin["'],\s*["'][*]`)
	securityHeaderWildcardCreds = regexp.MustCompile(`w\.Header\(\)\.Set\(["']Access-Control-Allow-Credentials["'],\s*["']true`)
	securityHeaderXFrameOptions = regexp.MustCompile(`w\.Header\(\)\.Set\(["']X-Frame-Options["']`)
	securityHeaderXContentType  = regexp.MustCompile(`w\.Header\(\)\.Set\(["']X-Content-Type-Options["']`)
	securityHeaderXSSProtection = regexp.MustCompile(`w\.Header\(\)\.Set\(["']X-XSS-Protection["']`)
	securityHeaderHSTS          = regexp.MustCompile(`w\.Header\(\)\.Set\(["']Strict-Transport-Security["']`)
	securityHeaderWrites        = regexp.MustCompile(`w\.(Write|WriteHeader|WriteString)`)
	securityHeaderEncoder       = regexp.MustCompile(`(json|xml)\.NewEncoder\(w\)`)
	securityHeaderDelegates     = regexp.MustCompile(`\.ServeHTTP\s*\(`)
)

// Check analyzes code for proper security header implementation
func (r *SecurityHeadersRule) Check(content string, filepath string) ([]Violation, error) {
	var violations []Violation

	// Test files are not production API surfaces: httptest handlers and table
	// fixtures legitimately write to a recorder without security headers. The
	// generic custom-pattern scanner already excludes *_test.go; the standards
	// path scans them, so skip them here to avoid false positives. Mirrors
	// scanners/custom.go shouldScanFile.
	if strings.HasSuffix(filepath, "_test.go") || strings.Contains(strings.ToLower(filepath), "_test.") {
		return violations, nil
	}

	// Check for HTTP response writer usage
	if !strings.Contains(content, "http.ResponseWriter") {
		// Not an HTTP handler, skip
		return violations, nil
	}

	// CORS is opt-in: an absent Access-Control-Allow-Origin is correct for
	// same-origin APIs, so only insecure opt-in configurations are findings.
	if securityHeaderWildcardCORS.MatchString(content) && securityHeaderWildcardCreds.MatchString(content) {
		violations = append(violations, Violation{
			RuleID:   "security_headers",
			Severity: "critical",
			Message:  "Insecure CORS configuration: wildcard origin with credentials enabled",
			File:     filepath,
			Line:     0,
		})
	}

	// Check for security headers
	hasXFrameOptions := securityHeaderXFrameOptions.MatchString(content)
	hasXContentTypeOptions := securityHeaderXContentType.MatchString(content)
	hasXSSProtection := securityHeaderXSSProtection.MatchString(content)
	hasHSTS := securityHeaderHSTS.MatchString(content)

	// Check if the function handles API responses. Header-only middleware that
	// delegates through ServeHTTP is still part of the response path even when it
	// never calls Write itself.
	handlesResponse := securityHeaderWrites.MatchString(content) ||
		securityHeaderEncoder.MatchString(content) ||
		securityHeaderDelegates.MatchString(content)

	if handlesResponse {
		// Check for missing security headers
		if !hasXFrameOptions || !hasXContentTypeOptions || !hasXSSProtection || !hasHSTS {
			missingHeaders := []string{}
			if !hasXFrameOptions {
				missingHeaders = append(missingHeaders, "X-Frame-Options")
			}
			if !hasXContentTypeOptions {
				missingHeaders = append(missingHeaders, "X-Content-Type-Options")
			}
			if !hasXSSProtection {
				missingHeaders = append(missingHeaders, "X-XSS-Protection")
			}
			if !hasHSTS {
				missingHeaders = append(missingHeaders, "Strict-Transport-Security")
			}

			if len(missingHeaders) > 0 {
				violations = append(violations, Violation{
					RuleID:   "security_headers",
					Severity: "high",
					Message:  "Missing security headers: " + strings.Join(missingHeaders, ", "),
					File:     filepath,
					Line:     0,
				})
			}
		}
	}

	return violations, nil
}
