package fetch

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type metadataTransport func(*http.Request) (*http.Response, error)

func (f metadataTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// Stub the default client so the production probing path cannot contact the Hub.

func TestRepoOnlySizeProbe(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	payload := `[{"type":"file","size":234},{"type":"directory","size":1000}]`
	http.DefaultTransport = metadataTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "huggingface.co", req.URL.Host)
		require.Equal(t, http.MethodGet, req.Method)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	source := Source{Repo: RepoSpec{RepoID: "org/model", Revision: companionSHA}}
	n, err := ProbeSourceSize(t.Context(), source)
	require.NoError(t, err)
	require.EqualValues(t, 234, n)
	for _, payload = range []string{`[]`, `[`, `[{"size":9223372036854775807},{"size":1}]`, strings.Repeat("x", sizeProbeBodyLimit+1)} {
		_, err = ProbeSourceSize(t.Context(), source)
		require.Error(t, err)
	}
}

func TestOneByteProbeRequiresACompleteRange(t *testing.T) {
	for _, tc := range []struct {
		status int
		header string
		want   int64
	}{
		{206, "bytes 0-0/1934", 1934}, {206, "", 0}, {206, "bytes 1-1/1934", 0}, {404, "bytes 0-0/1934", 0}, {200, "", 1},
	} {
		client := &http.Client{Transport: metadataTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method == http.MethodHead {
				return &http.Response{StatusCode: 405, Body: http.NoBody}, nil
			}
			require.Equal(t, "bytes=0-0", req.Header.Get("Range"))
			return &http.Response{StatusCode: tc.status, ContentLength: 1, Header: http.Header{"Content-Range": {tc.header}}, Body: io.NopCloser(strings.NewReader("1"))}, nil
		})}
		n, err := probeURLSize(t.Context(), client, "https://models.example/x")
		require.Equal(t, tc.want, n, tc.header)
		require.Equal(t, tc.want == 0, err != nil, tc.header)
	}
}

func TestIncompleteRepoMetadataCannotEstablishAnInstallBound(t *testing.T) {
	repo := RepoSpec{RepoID: "org/model", Revision: companionSHA}
	client := &http.Client{Transport: metadataTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Link": {`<https://example.invalid/page2>; rel="next"`}}, Body: io.NopCloser(strings.NewReader(`[{"size":45}]`))}, nil
	})}
	_, err := probeRepoSize(t.Context(), client, repo)
	require.Error(t, err)
}
