package workbench

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWebViewReviewRechecksStoredOrigin(t *testing.T) { // [REQ:DVC-P1-007]
	f := setupStorage(t, ":memory:")
	const visit = `{"steps":[
        {"id":"check","kind":"webview-visible","target":"org.example.tickets","arguments":{"selector":"#book","origin":"https://app.test"}},
        {"id":"book","kind":"webview-click","target":"org.example.tickets","arguments":{"selector":"#book","origin":"https://app.test"}}
    ]}`
	p := program{Kind: "device", Name: "WebView visit", Definition: json.RawMessage(strings.Replace(visit, "#book", "iframe >> #book", 1))}
	f.request(t, "POST", "programs", p, 400, nil)
	p.Definition = json.RawMessage(visit)
	f.request(t, "POST", "programs", p, 200, &p)
	req := launch{DeviceID: "test-target", Version: 1}
	path := "programs/" + p.ID + "/review"
	f.request(t, "POST", path, req, 200, nil)
	_, err := f.db.ExecContext(context.Background(), "UPDATE workbench_revisions SET definition=? WHERE id=?", strings.Replace(visit, "https://app.test", "https://other.test", 1), p.ID)
	require.NoError(t, err)
	f.request(t, "POST", path, req, 400, nil)
	require.Zero(t, f.calls)
}
