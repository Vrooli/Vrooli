package domains

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func fixtureXZip(t *testing.T, posts string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive.zip")
	out, err := os.Create(path)
	require.NoError(t, err)
	z := zip.NewWriter(out)
	for key, body := range map[string]string{
		"data/account.js":         `window.YTD.account.part0 = [{"account":{"accountId":"123","username":"Writer","email":"secret@example.test"}}]`,
		"data/direct-messages.js": "bad js containing a private message",
		"data/likes.js":           "also cannot parse",
		"data/tweets.js":          posts,
	} {
		w, err := z.Create(key)
		require.NoError(t, err)
		_, err = w.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	require.NoError(t, out.Close())
	return path
}
func TestArchiveEntriesOnly(t *testing.T) {
	path := fixtureXZip(t, `window.YTD.tweets.part0 = [{"tweet":{"id_str":"100","full_text":"hello","created_at":"2025-03-29T12:03:00Z","unknown":"not sent","quoted_status":{"full_text":"other writing"}}}];`)
	x, err := readXArchive(path)
	require.NoError(t, err)
	require.Equal(t, "123", x.owner)
	require.Equal(t, "writer", x.handle)
	require.Len(t, x.pages, 1)
	body := string(x.pages[0][0])
	require.Contains(t, body, `"quoted_status":true`)
	for _, secret := range []string{"not sent", "private message", "secret@example.test", "other writing"} {
		require.NotContains(t, body, secret)
	}
	for _, raw := range []string{`window.YTD.direct_messages.part0 = []`, `window.YTD.tweets.part0 = []; someCode()`, `window.YTD.tweets.part0 = [{"messageCreate":{"text":"private"}}]`} {
		_, err = readXArchive(fixtureXZip(t, raw))
		require.Error(t, err)
	}
}
func TestArchiveCheckpoint(t *testing.T) {
	var rows []string
	for i := 1; i <= 501; i++ {
		rows = append(rows, fmt.Sprintf(`{"tweet":{"id_str":"%d","full_text":"words"}}`, i))
	}
	path := fixtureXZip(t, "window.YTD.tweets.part0 = ["+strings.Join(rows, ",")+"]")
	rev := "10"
	count := 0
	send := func(method, route string, b any, key string) ([]byte, error) {
		count++
		page := b.(map[string]any)
		require.Equal(t, "POST", method)
		require.Equal(t, "123", page["accountId"])
		require.Equal(t, "writer", page["publication"])
		require.Equal(t, fmt.Sprintf(".x%d", count-1), key)
		if count == 1 {
			require.Equal(t, 2, page["pageLimit"])
			require.Len(t, page["rows"].([]json.RawMessage), 500)
			return []byte(`{"id":"demo","status":"partial","pages":1,"revision":1}`), nil
		}
		require.Equal(t, "/models/collections/demo/resume", route)
		require.Equal(t, "1", rev)
		require.Len(t, page["rows"].([]json.RawMessage), 1)
		return []byte(`{"id":"demo","status":"review","pages":2,"revision":2}`), nil
	}
	require.NoError(t, collectXArchive(path, "/models/corpora/sample/collections", map[string]any{"authorId": "123"}, &rev, send))
	require.Equal(t, 2, count)
}
