package domains

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type auditRecordedClient struct {
	method, path string
	body         map[string]any
	response     string
}

func (c *auditRecordedClient) RequestWithHeaders(method, path string, _ url.Values, body any, _ map[string]string) ([]byte, error) {
	c.method, c.path = method, path
	switch payload := body.(type) {
	case json.RawMessage:
		_ = json.Unmarshal(payload, &c.body)
	case []byte:
		_ = json.Unmarshal(payload, &c.body)
	default:
		raw, _ := json.Marshal(body)
		_ = json.Unmarshal(raw, &c.body)
	}
	return []byte(c.response), nil
}

func TestManuscriptAuditCLIReceiptAndRequest(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.json")
	copyPath := filepath.Join(dir, "copy.md")
	receipt := filepath.Join(dir, "receipt.json")
	require.NoError(t, os.WriteFile(plan, []byte(`{"title":"Synthetic"}`), 0600))
	require.NoError(t, os.WriteFile(copyPath, []byte("# Synthetic\n\n## One\n\nText.\n"), 0600))
	client := &auditRecordedClient{response: `{"status":"complete","chapters":[{"chapter":2,"findings":[{"actualQuote":"Text."}]}]}`}
	var output bytes.Buffer
	err := manuscriptAuditCommand(client, []string{"--plan", plan, "--copy", copyPath, "--chapter", "2", "--out", receipt}, &output)
	require.NoError(t, err)
	require.Equal(t, "POST", client.method)
	require.Equal(t, "/studio/manuscript/audit", client.path)
	require.Equal(t, `{"title":"Synthetic"}`, client.body["plan"])
	require.Equal(t, "# Synthetic\n\n## One\n\nText.\n", client.body["manuscript"])
	require.EqualValues(t, 2, client.body["chapter"])
	data, err := os.ReadFile(receipt)
	require.NoError(t, err)
	require.JSONEq(t, client.response, string(data))
	require.JSONEq(t, client.response, output.String())
	info, err := os.Stat(receipt)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	require.ErrorIs(t, writeNewManuscript(receipt, "again"), os.ErrExist)
	output.Reset()
	require.ErrorContains(t, manuscriptAuditCommand(client, []string{"--plan", plan, "--copy", copyPath, "--out", receipt}, &output), "receipt file exists")
	require.Empty(t, output.String())
}

func TestManuscriptAuditCLIFlagsUnavailableAndBadUsage(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "plan.json")
	copyPath := filepath.Join(dir, "copy.md")
	receipt := filepath.Join(dir, "receipt.json")
	require.NoError(t, os.WriteFile(plan, []byte(`{}`), 0600))
	require.NoError(t, os.WriteFile(copyPath, []byte("copy"), 0600))
	client := &auditRecordedClient{response: `{"status":"unavailable","guarantee":"none","unavailableReason":"local gateway unavailable"}`}
	var output bytes.Buffer
	err := manuscriptAuditCommand(client, []string{"--plan", plan, "--copy", copyPath, "--out", receipt}, &output)
	require.ErrorContains(t, err, "unavailable")
	require.Contains(t, output.String(), `"guarantee": "none"`)
	data, readErr := os.ReadFile(receipt)
	require.NoError(t, readErr)
	require.Contains(t, string(data), "local gateway unavailable")

	var bad bytes.Buffer
	require.ErrorContains(t, manuscriptAuditCommand(client, []string{"--plan", plan}, &bad), "use write manuscript audit")
	require.ErrorContains(t, manuscriptAuditCommand(client, []string{"--plan", plan, "--copy", copyPath, "--chapter", "-1"}, &bad), "use write manuscript audit")
	require.ErrorContains(t, manuscriptAuditCommand(client, []string{"--plan", plan, "--copy", filepath.Join(dir, "missing.md")}, &bad), "no such file")
	require.NoError(t, os.WriteFile(copyPath, []byte{0xff}, 0600))
	require.ErrorContains(t, manuscriptAuditCommand(client, []string{"--plan", plan, "--copy", copyPath}, &bad), "UTF-8")
}

func TestManuscriptAuditHelpMentionsNoLibraryWrite(t *testing.T) {
	var output bytes.Buffer
	require.NoError(t, manuscriptCommand(&auditRecordedClient{}, []string{"audit", "--help"}, &output))
	require.False(t, strings.Contains(output.String(), "POST"))
	require.Contains(t, output.String(), "no acceptance decision")
}

type auditSequencedClient struct {
	chapters []int
	timeouts []time.Duration
	body     map[string]any
	handler  func(chapter int, timeout time.Duration) ([]byte, error)
}

func (c *auditSequencedClient) RequestWithHeaders(method, path string, _ url.Values, body any, _ map[string]string) ([]byte, error) {
	return c.RequestWithHeadersTimeout(method, path, nil, body, nil, defaultAuditTimeout)
}

func (c *auditSequencedClient) RequestWithHeadersTimeout(method, path string, _ url.Values, body any, _ map[string]string, timeout time.Duration) ([]byte, error) {
	raw, _ := json.Marshal(body)
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	chapter := int(payload["chapter"].(float64))
	c.chapters = append(c.chapters, chapter)
	c.timeouts = append(c.timeouts, timeout)
	c.body = payload
	return c.handler(chapter, timeout)
}

func requireJSON(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatal(err)
	}
}

func auditTestResponse(plan, copyText, title string, chapter, headingLine int, status, reason string, findings, skipped int) []byte {
	resp := auditResponse{
		Workflow: "manuscript-continuity-audit", Status: status, Notice: "notice",
		PlanTitle: "Synthetic", PlanSHA256: auditDigest([]byte(plan)), ManuscriptSHA256: auditDigest([]byte(copyText)),
		Role: "write.default", LocalOnly: true, CPUOnly: false, Uploaded: false, Stored: false,
		AutomaticApproval: false, HumanReview: "required", Decision: "none", Guarantee: "none",
		UnavailableReason: reason,
		Summary:           auditSummary{ChaptersRequested: 1},
		Chapters: []auditChapter{{
			Chapter: chapter, Title: title, HeadingLine: headingLine, Status: status,
			UnavailableReason: reason, Findings: []json.RawMessage{}, Skipped: []json.RawMessage{},
		}},
	}
	if status == "complete" {
		resp.Summary.ChaptersAudited = 1
		resp.Summary.Assertions = findings
		resp.Summary.Skipped = skipped
		resp.Chapters[0].Provider, resp.Chapters[0].Model = "local", "model"
		for i := 0; i < findings; i++ {
			resp.Chapters[0].Findings = append(resp.Chapters[0].Findings, json.RawMessage(`{"summary":"s"}`))
		}
		for i := 0; i < skipped; i++ {
			resp.Chapters[0].Skipped = append(resp.Chapters[0].Skipped, json.RawMessage(`{"reason":"r"}`))
		}
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		panic(err)
	}
	return raw
}

func writeAuditFixtures(t *testing.T, chapters ...string) (string, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	planPath := filepath.Join(dir, "plan.json")
	copyPath := filepath.Join(dir, "copy.md")
	receipt := filepath.Join(dir, "receipt.json")
	planChapters := make([]map[string]any, len(chapters))
	for i, title := range chapters {
		planChapters[i] = map[string]any{"title": title}
	}
	plan := map[string]any{"title": "Synthetic", "chapters": planChapters}
	planRaw, err := json.Marshal(plan)
	require.NoError(t, err)
	var copyText strings.Builder
	copyText.WriteString("# Synthetic\n")
	for i, title := range chapters {
		copyText.WriteString("\n## " + title + "\n\nChapter " + string(rune('A'+i)) + " text.\n")
	}
	require.NoError(t, os.WriteFile(planPath, planRaw, 0600))
	require.NoError(t, os.WriteFile(copyPath, []byte(copyText.String()), 0600))
	return planPath, copyPath, receipt, copyText.String()
}

func TestManuscriptAuditCLIWholeBookUsesBoundedPerChapterRequests(t *testing.T) {
	planPath, copyPath, receipt, copyText := writeAuditFixtures(t, "One", "Two")
	planRaw, err := os.ReadFile(planPath)
	require.NoError(t, err)
	titles := []string{"One", "Two"}
	lines := []int{3, 6}
	client := &auditSequencedClient{handler: func(chapter int, _ time.Duration) ([]byte, error) {
		return auditTestResponse(string(planRaw), copyText, titles[chapter-1], chapter, lines[chapter-1], "complete", "", 1, 1), nil
	}}
	var output bytes.Buffer
	require.NoError(t, manuscriptAuditCommand(client, []string{"--plan", planPath, "--copy", copyPath, "--out", receipt}, &output))
	require.Equal(t, []int{1, 2}, client.chapters)
	require.Equal(t, []time.Duration{defaultAuditTimeout, defaultAuditTimeout}, client.timeouts)
	require.Equal(t, string(planRaw), client.body["plan"])
	require.Equal(t, copyText, client.body["manuscript"])
	var merged auditResponse
	requireJSON(t, output.Bytes(), &merged)
	require.Equal(t, "complete", merged.Status)
	require.Equal(t, auditDigest(planRaw), merged.PlanSHA256)
	require.Equal(t, auditDigest([]byte(copyText)), merged.ManuscriptSHA256)
	require.Equal(t, auditSummary{ChaptersRequested: 2, ChaptersAudited: 2, Assertions: 2, Skipped: 2}, merged.Summary)
	require.Len(t, merged.Chapters, 2)
	require.Equal(t, "One", merged.Chapters[0].Title)
	require.Equal(t, "Two", merged.Chapters[1].Title)
	require.Equal(t, "local", merged.Provider)
	require.Equal(t, "model", merged.Model)
	data, err := os.ReadFile(receipt)
	require.NoError(t, err)
	require.JSONEq(t, output.String(), string(data))
	info, err := os.Stat(receipt)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestManuscriptAuditCLIWholeBookStopsAndWritesPartialReceipt(t *testing.T) {
	planPath, copyPath, receipt, copyText := writeAuditFixtures(t, "One", "Two", "Three")
	planRaw, err := os.ReadFile(planPath)
	require.NoError(t, err)
	client := &auditSequencedClient{handler: func(chapter int, _ time.Duration) ([]byte, error) {
		if chapter == 1 {
			return auditTestResponse(string(planRaw), copyText, "One", 1, 3, "complete", "", 1, 0), nil
		}
		if chapter == 2 {
			return auditTestResponse(string(planRaw), copyText, "Two", 2, 6, "unavailable", "local AI Gateway audit unavailable: gateway down", 0, 0), nil
		}
		t.Fatalf("chapter %d must not be requested after an unavailable chapter", chapter)
		return nil, nil
	}}
	var output bytes.Buffer
	err = manuscriptAuditCommand(client, []string{"--plan", planPath, "--copy", copyPath, "--out", receipt}, &output)
	require.ErrorContains(t, err, "continuity audit partial")
	require.ErrorContains(t, err, "gateway down")
	require.Equal(t, []int{1, 2}, client.chapters)
	var merged auditResponse
	requireJSON(t, output.Bytes(), &merged)
	require.Equal(t, "partial", merged.Status)
	require.Equal(t, auditSummary{ChaptersRequested: 3, ChaptersAudited: 1, Assertions: 1}, merged.Summary)
	require.Len(t, merged.Chapters, 3)
	require.Equal(t, "unavailable", merged.Chapters[1].Status)
	require.Contains(t, merged.Chapters[1].UnavailableReason, "gateway down")
	require.Equal(t, "unavailable", merged.Chapters[2].Status)
	require.Contains(t, merged.Chapters[2].UnavailableReason, "not attempted")
	data, readErr := os.ReadFile(receipt)
	require.NoError(t, readErr)
	require.JSONEq(t, output.String(), string(data))
}

func TestManuscriptAuditCLIWholeBookTimeoutFailsClosed(t *testing.T) {
	planPath, copyPath, receipt, copyText := writeAuditFixtures(t, "One", "Two", "Three")
	planRaw, err := os.ReadFile(planPath)
	require.NoError(t, err)
	client := &auditSequencedClient{handler: func(chapter int, timeout time.Duration) ([]byte, error) {
		if chapter == 1 {
			return auditTestResponse(string(planRaw), copyText, "One", 1, 3, "complete", "", 1, 0), nil
		}
		require.Equal(t, 5*time.Second, timeout)
		return nil, context.DeadlineExceeded
	}}
	var output bytes.Buffer
	err = manuscriptAuditCommand(client, []string{"--plan", planPath, "--copy", copyPath, "--timeout", "5s", "--out", receipt}, &output)
	require.ErrorContains(t, err, "continuity audit partial")
	require.ErrorContains(t, err, "deadline exceeded")
	require.Equal(t, []int{1, 2}, client.chapters)
	require.Equal(t, []time.Duration{5 * time.Second, 5 * time.Second}, client.timeouts)
	var merged auditResponse
	requireJSON(t, output.Bytes(), &merged)
	require.Equal(t, "partial", merged.Status)
	require.Len(t, merged.Chapters, 3)
	require.Contains(t, merged.Chapters[1].UnavailableReason, "request failed")
	require.Contains(t, merged.Chapters[2].UnavailableReason, "not attempted")
	require.Equal(t, auditDigest(planRaw), merged.PlanSHA256)
	require.Equal(t, auditDigest([]byte(copyText)), merged.ManuscriptSHA256)
	data, readErr := os.ReadFile(receipt)
	require.NoError(t, readErr)
	require.JSONEq(t, output.String(), string(data))
}

func TestManuscriptAuditCLIWholeBookRejectsMismatchedHashAndFirstTransportFailure(t *testing.T) {
	planPath, copyPath, receipt, copyText := writeAuditFixtures(t, "One", "Two")
	planRaw, err := os.ReadFile(planPath)
	require.NoError(t, err)
	bad := auditTestResponse(string(planRaw), copyText, "One", 1, 3, "complete", "", 1, 0)
	bad = bytes.Replace(bad, []byte(auditDigest([]byte(copyText))), []byte(strings.Repeat("0", 64)), 1)
	client := &auditSequencedClient{handler: func(int, time.Duration) ([]byte, error) { return bad, nil }}
	var output bytes.Buffer
	err = manuscriptAuditCommand(client, []string{"--plan", planPath, "--copy", copyPath, "--out", receipt}, &output)
	require.ErrorContains(t, err, "continuity audit unavailable")
	require.ErrorContains(t, err, "digest")
	require.Equal(t, []int{1}, client.chapters)
	var merged auditResponse
	requireJSON(t, output.Bytes(), &merged)
	require.Equal(t, "unavailable", merged.Status)
	require.Equal(t, 0, merged.Summary.ChaptersAudited)
	require.Len(t, merged.Chapters, 2)

	receipt2 := filepath.Join(t.TempDir(), "receipt.json")
	client2 := &auditSequencedClient{handler: func(int, time.Duration) ([]byte, error) {
		return nil, context.Canceled
	}}
	output.Reset()
	err = manuscriptAuditCommand(client2, []string{"--plan", planPath, "--copy", copyPath, "--out", receipt2}, &output)
	require.ErrorContains(t, err, "continuity audit unavailable")
	require.Equal(t, []int{1}, client2.chapters)
	var failed auditResponse
	requireJSON(t, output.Bytes(), &failed)
	require.Equal(t, "unavailable", failed.Status)
	require.Equal(t, auditDigest(planRaw), failed.PlanSHA256)
	require.Equal(t, auditDigest([]byte(copyText)), failed.ManuscriptSHA256)
	require.Contains(t, failed.Chapters[0].UnavailableReason, "canceled")
	data, readErr := os.ReadFile(receipt2)
	require.NoError(t, readErr)
	require.JSONEq(t, output.String(), string(data))
}

func TestManuscriptAuditCLIRejectsNonPositiveTimeout(t *testing.T) {
	planPath, copyPath, _, _ := writeAuditFixtures(t, "One")
	var output bytes.Buffer
	require.ErrorContains(t, manuscriptAuditCommand(&auditRecordedClient{}, []string{"--plan", planPath, "--copy", copyPath, "--timeout", "0s"}, &output), "use write manuscript audit")
}
