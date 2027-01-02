package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestManuscriptAuditWholeBookHTTPDeadlineCancelsSlowChapter(t *testing.T) {
	var planPath, copyPath, receipt string
	dir := t.TempDir()
	planPath = filepath.Join(dir, "plan.json")
	copyPath = filepath.Join(dir, "copy.md")
	receipt = filepath.Join(dir, "receipt.json")
	plan := `{"title":"Synthetic","chapters":[{"title":"One"},{"title":"Two"},{"title":"Three"}]}`
	copyText := "# Synthetic\n\n## One\n\nFirst chapter text.\n\n## Two\n\nSecond chapter text.\n\n## Three\n\nThird chapter text.\n"
	require.NoError(t, os.WriteFile(planPath, []byte(plan), 0600))
	require.NoError(t, os.WriteFile(copyPath, []byte(copyText), 0600))
	planSum := sha256.Sum256([]byte(plan))
	copySum := sha256.Sum256([]byte(copyText))
	planSHA, copySHA := hex.EncodeToString(planSum[:]), hex.EncodeToString(copySum[:])
	serverCanceled := make(chan struct{}, 1)
	var requested []int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/health") {
			fmt.Fprint(w, `{"status":"healthy"}`)
			return
		}
		if r.URL.Path != "/api/v1/studio/manuscript/audit" {
			http.Error(w, "unexpected path", 404)
			return
		}
		var body struct {
			Plan, Manuscript string
			Chapter          int
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", 400)
			return
		}
		requested = append(requested, body.Chapter)
		if body.Chapter == 2 {
			<-r.Context().Done()
			serverCanceled <- struct{}{}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"workflow":"manuscript-continuity-audit","status":"complete","notice":"notice","planTitle":"Synthetic","planSha256":%q,"manuscriptSha256":%q,"role":"write.default","provider":"local","model":"model","localOnly":true,"cpuOnly":false,"uploaded":false,"stored":false,"automaticApproval":false,"humanReview":"required","decision":"none","guarantee":"none","summary":{"chaptersRequested":1,"chaptersAudited":1,"assertions":0,"skipped":0},"chapters":[{"chapter":1,"title":"One","headingLine":3,"status":"complete","provider":"local","model":"model","findings":[]}]}`, planSHA, copySHA)
	}))
	defer server.Close()
	app, err := NewApp()
	require.NoError(t, err)
	cmd := []string{"--api-base", server.URL, "write", "manuscript", "audit", "--plan", planPath, "--copy", copyPath, "--timeout", "200ms", "--out", receipt}
	err = app.Run(cmd)
	require.ErrorContains(t, err, "continuity audit partial")
	require.ErrorContains(t, err, "Timeout exceeded")
	select {
	case <-serverCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not observe cancellation of the timed-out chapter request")
	}
	require.Equal(t, []int{1, 2}, requested)
	raw, err := os.ReadFile(receipt)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"status": "partial"`)
	require.Contains(t, string(raw), `"manuscriptSha256": "`+copySHA+`"`)
	require.Contains(t, string(raw), `"chapter": 3`)
	require.Contains(t, string(raw), "not attempted")
}
