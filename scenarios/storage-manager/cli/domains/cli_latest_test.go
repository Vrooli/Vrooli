package domains

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLatestStorageDoesNotFallBackOnOlderOwner(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		http.NotFound(w, r)
	}))
	defer server.Close()
	var out bytes.Buffer
	err := latestStorageCommand(server.Client(), server.URL, &out)([]string{"--json"})
	if err == nil || len(requests) != 1 || requests[0] != "GET /api/v1/census/latest" || out.Len() != 0 {
		t.Fatalf("legacy compatibility should fail visibly: requests %v output %q error %v", requests, out.String(), err)
	}
}
