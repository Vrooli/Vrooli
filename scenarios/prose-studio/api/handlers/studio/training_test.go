package studio

import (
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivateTrainingAccess(t *testing.T) {
	h := trainingOwner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, test := range []struct {
		header, value string
		want          int
	}{
		{"", "", 204}, {"Sec-Fetch-Site", "cross-site", 403}, {"X-Forwarded-Host", "public.example", 403}, {"X-Agent-Identity-Token", "test", 403}, {"Authorization", "Bearer forged", 403},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "http://localhost/api/v1/models/jobs/run", nil)
		r.RemoteAddr = "127.0.0.1:12345"
		if test.header != "" {
			r.Header.Set(test.header, test.value)
		}
		h.ServeHTTP(w, r)
		require.Equal(t, test.want, w.Code, test.header)
	}
}
