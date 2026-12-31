package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadJSONRejectsPartialAndOversizedBodies(t *testing.T) {
	for _, tc := range []struct {
		name, body      string
		valid, tooLarge bool
	}{
		{"exact limit", `{"v":1} `, true, false},
		{"unknown field", `{"a":1}`, true, false},
		{"blank", "", false, false},
		{"null", " null ", false, false},
		{"trailing document", "{} {}", false, false},
		{"bad tail", "{}!", false, false},
		{"unclosed", `{"v":1`, false, false},
		{"too large after document", "{}       ", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, chunked := range []bool{false, true} {
				req := httptest.NewRequest("PUT", "/", strings.NewReader(tc.body))
				if chunked {
					req.ContentLength = -1
				}
				var value struct{ V int }
				err := ReadJSON(httptest.NewRecorder(), req, 8, &value)
				var limit *http.MaxBytesError
				if (err == nil) != tc.valid || errors.As(err, &limit) != tc.tooLarge {
					t.Fatalf("chunked=%t got %v", chunked, err)
				}
			}
		})
	}
}
