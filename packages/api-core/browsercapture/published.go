package browsercapture

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

// Published retrieves a file named in an existing report. Callers authorize the
// exact relative reference before using this method. The archive verifies the
// manifest and integrity before serving bytes. Neither an arbitrary request
// path nor a caller's headers or cookies cross the private connection.
func (c Client) Published(ctx context.Context, ref string) (data []byte, png bool, err error) {
	id, rel, ok := strings.Cut(ref, "/artifacts/")
	parsed, e := uuid.Parse(id)
	if e != nil || parsed.String() != id || !ok || !fs.ValidPath(rel) || rel == "." || len(rel) > 512 {
		return nil, false, fmt.Errorf("invalid archive reference")
	}
	for _, part := range strings.Split(rel, "/") {
		if url.PathEscape(part) != part || strings.ContainsAny(part, "\\%?#") {
			return nil, false, fmt.Errorf("invalid archive path")
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.BaseURL, "/")+Path+"bundles/"+ref, nil)
	if err != nil {
		return nil, false, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("archive returned HTTP %d", res.StatusCode)
	}
	const limit = 20 << 20
	data, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) == 0 || len(data) > limit {
		return nil, false, fmt.Errorf("archive object unavailable or too large")
	}
	png = strings.HasPrefix(rel, "pixels/") && strings.HasSuffix(rel, ".png") && res.Header.Get("Content-Type") == "image/png" && http.DetectContentType(data) == "image/png"
	return data, png, nil
}
