package n8n

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

// ValidateHTTPMockConfig enforces the security properties independently of the
// Workspace Sandbox provider; no caller-supplied value becomes a command or path.
func ValidateHTTPMockConfig(config HTTPMockConfig) error {
	if !httpMockNameRE.MatchString(config.Name) || !httpMockVersionRE.MatchString(config.Version) {
		return errors.New("HTTP mock name or version is invalid")
	}
	if len(config.Fixtures) == 0 || len(config.Fixtures) > maxSyntheticHTTPMockFixtures {
		return fmt.Errorf("HTTP mock requires 1 to %d fixtures", maxSyntheticHTTPMockFixtures)
	}
	seen := map[string]struct{}{}
	total := 0
	for index := range config.Fixtures {
		fixture := &config.Fixtures[index]
		fixture.Host = strings.ToLower(strings.TrimSpace(fixture.Host))
		fixture.Method = strings.ToUpper(strings.TrimSpace(fixture.Method))
		fixture.Path = strings.TrimSpace(fixture.Path)
		fixture.Query = strings.TrimSpace(fixture.Query)
		fixture.ContentType = strings.ToLower(strings.TrimSpace(fixture.ContentType))
		if len(fixture.Host) > 253 || !httpMockHostPattern.MatchString(fixture.Host) {
			return fmt.Errorf("fixture %d host must be an exact *.synthetic.invalid hostname", index)
		}
		if !validHTTPMockMethod(fixture.Method) {
			return fmt.Errorf("fixture %d method is unsupported", index)
		}
		if !validHTTPMockPath(fixture.Path) {
			return fmt.Errorf("fixture %d path is unsafe or not exact", index)
		}
		if fixture.Path == "/__vrooli_health" {
			return fmt.Errorf("fixture %d path is reserved", index)
		}
		query, err := normalizeHTTPMockQuery(fixture.Query)
		if err != nil {
			return fmt.Errorf("fixture %d query: %w", index, err)
		}
		fixture.Query = query
		if fixture.Status < 200 || fixture.Status > 599 || fixture.Status >= 300 && fixture.Status < 400 {
			return fmt.Errorf("fixture %d status cannot redirect", index)
		}
		if fixture.ContentType == "" {
			fixture.ContentType = "application/json"
		}
		switch fixture.ContentType {
		case "application/json", "text/plain", "application/xml":
		default:
			return fmt.Errorf("fixture %d content type is not allowed", index)
		}
		if len(fixture.Body) > maxSyntheticHTTPMockBodyBytes || !utf8.ValidString(fixture.Body) || strings.ContainsRune(fixture.Body, '\x00') {
			return fmt.Errorf("fixture %d body is unsafe or exceeds %d bytes", index, maxSyntheticHTTPMockBodyBytes)
		}
		total += len(fixture.Body)
		if total > maxSyntheticHTTPMockTotalBytes {
			return fmt.Errorf("combined HTTP mock bodies exceed %d bytes", maxSyntheticHTTPMockTotalBytes)
		}
		if err := validateHTTPMockBody(*fixture); err != nil {
			return fmt.Errorf("fixture %d body: %w", index, err)
		}
		key := fixture.Method + " " + fixture.Host + " " + fixture.Path + "?" + fixture.Query
		if _, exists := seen[key]; exists {
			return fmt.Errorf("fixture %d duplicates a route", index)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func normalizeHTTPMockQuery(query string) (string, error) {
	if len(query) > maxSyntheticHTTPMockQueryBytes {
		return "", fmt.Errorf("query exceeds %d bytes", maxSyntheticHTTPMockQueryBytes)
	}
	if query == "" {
		return "", nil
	}
	values, err := url.ParseQuery(query)
	if err != nil {
		return "", errors.New("query must be valid form-encoded key/value pairs")
	}
	if len(values) == 0 || len(values) > maxSyntheticHTTPMockQueryPairs {
		return "", fmt.Errorf("query requires 1 to %d unique keys", maxSyntheticHTTPMockQueryPairs)
	}
	for key, items := range values {
		if !httpMockQueryKey.MatchString(key) || len(items) != 1 {
			return "", errors.New("query keys must be bounded identifiers with one value each")
		}
		if sensitiveHTTPMockField(key) {
			return "", fmt.Errorf("sensitive query key %q is not allowed", key)
		}
		if len(items[0]) > 512 || strings.ContainsAny(items[0], "\x00\r\n") {
			return "", errors.New("query values must be at most 512 bytes and contain no control characters")
		}
		if httpMockCredential.MatchString(items[0]) {
			return "", errors.New("query value contains a credential-shaped value")
		}
		for _, email := range httpMockEmail.FindAllString(items[0], -1) {
			if !strings.HasSuffix(strings.ToLower(email), ".invalid") {
				return "", errors.New("query value contains a non-synthetic email address")
			}
		}
	}
	canonical := values.Encode()
	if len(canonical) > maxSyntheticHTTPMockQueryBytes {
		return "", fmt.Errorf("canonical query exceeds %d bytes", maxSyntheticHTTPMockQueryBytes)
	}
	return canonical, nil
}

func validHTTPMockMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return true
	default:
		return false
	}
}

func validHTTPMockPath(path string) bool {
	if path == "" || len(path) > 2048 || path[0] != '/' || strings.ContainsAny(path, "?#%\\\x00") {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "." || segment == ".." || segment != "" && !httpMockSegment.MatchString(segment) {
			return false
		}
	}
	return true
}

func validateHTTPMockBody(fixture HTTPMockFixture) error {
	switch fixture.ContentType {
	case "application/json":
		if !json.Valid([]byte(fixture.Body)) {
			return errors.New("invalid JSON")
		}
		var value any
		if err := json.Unmarshal([]byte(fixture.Body), &value); err != nil {
			return errors.New("invalid JSON")
		}
		if err := rejectHTTPMockSensitiveFields(value); err != nil {
			return err
		}
	case "application/xml":
		decoder := xml.NewDecoder(strings.NewReader(fixture.Body))
		decoder.Strict = true
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return fmt.Errorf("invalid XML: %w", err)
			}
			switch typed := token.(type) {
			case xml.StartElement:
				if sensitiveHTTPMockField(typed.Name.Local) {
					return fmt.Errorf("sensitive XML element %q is not allowed", typed.Name.Local)
				}
			case xml.Directive, xml.ProcInst:
				return errors.New("XML directives and processing instructions are not allowed")
			}
		}
	}
	if httpMockCredential.MatchString(fixture.Body) {
		return errors.New("credential-shaped value is not allowed")
	}
	for _, email := range httpMockEmail.FindAllString(fixture.Body, -1) {
		if !strings.HasSuffix(strings.ToLower(email), ".invalid") {
			return errors.New("non-synthetic email is not allowed")
		}
	}
	return nil
}

func rejectHTTPMockSensitiveFields(value any) error {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if sensitiveHTTPMockField(key) {
				return fmt.Errorf("sensitive field %q is not allowed", key)
			}
			if err := rejectHTTPMockSensitiveFields(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range typed {
			if err := rejectHTTPMockSensitiveFields(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func sensitiveHTTPMockField(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(key))
	for _, marker := range []string{"password", "passwd", "secret", "token", "authorization", "cookie", "apikey", "clientsecret", "privatekey"} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}

func parseHTTPMockConfig(data []byte) (HTTPMockConfig, []byte, string, error) {
	if len(data) == 0 || len(data) > MaxSyntheticHTTPMockConfigBytes {
		return HTTPMockConfig{}, nil, "", fmt.Errorf("HTTP mock config must be 1 to %d bytes", MaxSyntheticHTTPMockConfigBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := checkUniqueJSONValue(decoder); err != nil {
		return HTTPMockConfig{}, nil, "", fmt.Errorf("invalid HTTP mock config: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return HTTPMockConfig{}, nil, "", errors.New("HTTP mock config contains trailing JSON")
	}
	decoder = json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config HTTPMockConfig
	if err := decoder.Decode(&config); err != nil {
		return HTTPMockConfig{}, nil, "", fmt.Errorf("decode HTTP mock config: %w", err)
	}
	if err := ValidateHTTPMockConfig(config); err != nil {
		return HTTPMockConfig{}, nil, "", err
	}
	canonical, err := json.Marshal(config)
	if err != nil {
		return HTTPMockConfig{}, nil, "", fmt.Errorf("canonicalize HTTP mock config: %w", err)
	}
	digest := sha256.Sum256(canonical)
	return config, canonical, hex.EncodeToString(digest[:]), nil
}

func checkUniqueJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]struct{}{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate object key %q", key)
			}
			seen[key] = struct{}{}
			if err := checkUniqueJSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	case '[':
		for decoder.More() {
			if err := checkUniqueJSONValue(decoder); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	default:
		return errors.New("unexpected JSON delimiter")
	}
}
