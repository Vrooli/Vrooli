package domains

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	manuscriptAuditHelp = `prose-studio write manuscript audit --plan PLAN --copy MARKDOWN [--chapter N] [--timeout 10m] [--out FILE]
Compare one chapter or the whole copy with its plan through a local-only AI Gateway
request. Whole-book audits make one bounded HTTP request per chapter so each request
stays within the transport and server response window. Output is a private JSON
receipt with exact chapter/line pointers and quoted evidence checked against both
texts. Findings are advisory; no acceptance decision is made and nothing is written
to the library.`

	defaultAuditTimeout = 10 * time.Minute

	auditNotice = "Local-only semantic continuity comparison for a writer's review. Each finding quotes substrings mechanically checked against this copy and its plan. This does not grade prose, replace literal anchors or word-count checks, prove completeness or factual accuracy, or accept the manuscript; a human decides."
)

type auditSummary struct {
	ChaptersRequested, ChaptersAudited int
	Assertions, Skipped                int
}

type auditChapter struct {
	Chapter           int               `json:"chapter"`
	Title             string            `json:"title"`
	HeadingLine       int               `json:"headingLine"`
	Status            string            `json:"status"`
	UnavailableReason string            `json:"unavailableReason,omitempty"`
	Provider          string            `json:"provider,omitempty"`
	Model             string            `json:"model,omitempty"`
	Findings          []json.RawMessage `json:"findings"`
	Skipped           []json.RawMessage `json:"skipped,omitempty"`
}

type auditResponse struct {
	Workflow          string         `json:"workflow"`
	Status            string         `json:"status"`
	Notice            string         `json:"notice"`
	PlanTitle         string         `json:"planTitle,omitempty"`
	PlanSHA256        string         `json:"planSha256,omitempty"`
	ManuscriptSHA256  string         `json:"manuscriptSha256,omitempty"`
	Role              string         `json:"role"`
	Provider          string         `json:"provider,omitempty"`
	Model             string         `json:"model,omitempty"`
	LocalOnly         bool           `json:"localOnly"`
	CPUOnly           bool           `json:"cpuOnly"`
	Uploaded          bool           `json:"uploaded"`
	Stored            bool           `json:"stored"`
	AutomaticApproval bool           `json:"automaticApproval"`
	HumanReview       string         `json:"humanReview"`
	Decision          string         `json:"decision"`
	Guarantee         string         `json:"guarantee"`
	UnavailableReason string         `json:"unavailableReason,omitempty"`
	Summary           auditSummary   `json:"summary"`
	Chapters          []auditChapter `json:"chapters"`
}

type auditPlanHeading struct {
	Title string `json:"title"`
}

type auditPlanHeader struct {
	Title    string             `json:"title"`
	Chapters []auditPlanHeading `json:"chapters"`
}

// timeoutDeskClient lets the production client apply a per-request deadline.
type timeoutDeskClient interface {
	RequestWithHeadersTimeout(string, string, url.Values, any, map[string]string, time.Duration) ([]byte, error)
}

type studioDeskClient struct{ core *cliapp.ScenarioApp }

func (c studioDeskClient) RequestWithHeaders(method, path string, query url.Values, body any, headers map[string]string) ([]byte, error) {
	return c.core.RequestWithHeaders(method, path, query, body, headers)
}
func (c studioDeskClient) RequestWithHeadersTimeout(method, path string, query url.Values, body any, headers map[string]string, timeout time.Duration) ([]byte, error) {
	if c.core == nil {
		return nil, errors.New("API client is not configured")
	}
	if c.core.APIClient == nil || timeout <= 0 {
		return c.core.RequestWithHeaders(method, path, query, body, headers)
	}
	return c.core.APIClient.WithTimeout(timeout).RequestWithHeaders(method, c.core.APIPath(path), query, body, headers)
}

func auditRequest(client deskClient, payload []byte, timeout time.Duration) ([]byte, error) {
	path := studioPath + "/manuscript/audit"
	if timed, ok := client.(timeoutDeskClient); ok && timeout > 0 {
		return timed.RequestWithHeadersTimeout("POST", path, nil, json.RawMessage(payload), nil, timeout)
	}
	return client.RequestWithHeaders("POST", path, nil, json.RawMessage(payload), nil)
}

type auditOptions struct {
	plan, copyPath, receipt string
	chapter                 int
	timeout                 time.Duration
}

func manuscriptAuditCommand(client deskClient, args []string, out io.Writer) error {
	if isManuscriptHelp(args) {
		_, err := fmt.Fprintln(out, manuscriptAuditHelp)
		return err
	}
	opt, done, err := parseAuditOptions(args, out)
	if err != nil || done {
		return err
	}
	planData, err := readAuditText(opt.plan, "plan")
	if err != nil {
		return err
	}
	copyData, err := readAuditText(opt.copyPath, "copy")
	if err != nil {
		return err
	}
	var header auditPlanHeader
	if opt.chapter == 0 && json.Unmarshal(planData, &header) == nil && len(header.Chapters) > 0 {
		return auditWholeBook(client, planData, copyData, header, opt.timeout, opt.receipt, out)
	}
	return auditSingleChapter(client, opt, planData, copyData, out)
}

func parseAuditOptions(args []string, out io.Writer) (auditOptions, bool, error) {
	var opt auditOptions
	fs := flag.NewFlagSet("manuscript audit", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&opt.plan, "plan", "", "private JSON plan")
	fs.StringVar(&opt.copyPath, "copy", "", "manuscript Markdown copy to inspect")
	fs.IntVar(&opt.chapter, "chapter", 0, "one 1-based chapter; 0 audits every chapter")
	fs.DurationVar(&opt.timeout, "timeout", defaultAuditTimeout, "deadline for one chapter audit request")
	fs.StringVar(&opt.receipt, "out", "", "write the private JSON receipt to a new file")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opt, true, nil
		}
		return opt, false, err
	}
	if fs.NArg() != 0 || !completeFields(opt.plan, opt.copyPath) || opt.chapter < 0 || opt.timeout <= 0 {
		return opt, false, errors.New("use write manuscript audit --plan FILE --copy FILE [--chapter N] [--timeout 10m] [--out FILE]")
	}
	if opt.receipt != "" {
		if _, err := os.Stat(opt.receipt); err == nil {
			return opt, false, errors.New("receipt file exists; choose a new private path")
		} else if !errors.Is(err, os.ErrNotExist) {
			return opt, false, err
		}
	}
	return opt, false, nil
}

func auditSingleChapter(client deskClient, opt auditOptions, planData, copyData []byte, out io.Writer) error {
	payload, err := json.Marshal(map[string]any{"plan": string(planData), "manuscript": string(copyData), "chapter": opt.chapter})
	if err != nil {
		return err
	}
	if len(payload) > 1<<20 {
		return errors.New("plan and copy exceed the 1 MiB local audit request limit")
	}
	raw, err := auditRequest(client, payload, opt.timeout)
	if err != nil {
		return err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return fmt.Errorf("decode audit response: %w", err)
	}
	pretty.WriteByte('\n')
	var result struct {
		Status            string `json:"status"`
		UnavailableReason string `json:"unavailableReason"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return fmt.Errorf("decode audit response: %w", err)
	}
	if opt.receipt != "" {
		if err := writeNewManuscript(opt.receipt, pretty.String()); err != nil {
			return err
		}
	}
	if _, err := out.Write(pretty.Bytes()); err != nil {
		return err
	}
	if result.Status != "complete" {
		return auditIncomplete(result.Status, result.UnavailableReason)
	}
	return nil
}

func auditIncomplete(status, reason string) error {
	if reason = strings.TrimSpace(reason); reason == "" {
		reason = "the local audit did not complete"
	}
	if status == "" {
		status = "unavailable"
	}
	return fmt.Errorf("continuity audit %s: %s; no guarantee was produced", status, reason)
}

// auditWholeBook audits one chapter per bounded request and fails closed.
func auditWholeBook(client deskClient, planData, copyData []byte, header auditPlanHeader, timeout time.Duration, receipt string, out io.Writer) error {
	run := auditRun{client: client, planData: planData, copyData: copyData, header: header, timeout: timeout,
		planSHA: auditDigest(planData), copySHA: auditDigest(copyData)}
	total := len(header.Chapters)
	run.merged = auditResponse{
		Workflow: "manuscript-continuity-audit", Notice: auditNotice,
		PlanTitle: header.Title, PlanSHA256: run.planSHA, ManuscriptSHA256: run.copySHA,
		Role: "write.default", LocalOnly: true, CPUOnly: false, Uploaded: false, Stored: false,
		AutomaticApproval: false, HumanReview: "required", Decision: "none", Guarantee: "none",
		Summary:  auditSummary{ChaptersRequested: total},
		Chapters: []auditChapter{},
	}
	for n := 1; n <= total; n++ {
		stop, err := run.auditChapter(n, total)
		if err != nil {
			return err
		}
		if stop {
			break
		}
	}
	return run.finish(receipt, out)
}

type auditRun struct {
	client             deskClient
	planData, copyData []byte
	header             auditPlanHeader
	timeout            time.Duration
	planSHA, copySHA   string
	merged             auditResponse
	firstReason        string
	recordedResponse   bool
}

func (r *auditRun) auditChapter(n, total int) (bool, error) {
	payload, err := json.Marshal(map[string]any{"plan": string(r.planData), "manuscript": string(r.copyData), "chapter": n})
	if err != nil {
		return true, err
	}
	if len(payload) > 1<<20 {
		return true, errors.New("plan and copy exceed the 1 MiB local audit request limit")
	}
	raw, err := auditRequest(r.client, payload, r.timeout)
	if err != nil {
		if !auditUnavailableTransport(err) {
			return true, fmt.Errorf("chapter %d: %w", n, err)
		}
		r.failChapter(n, total, "local audit request failed: "+err.Error())
		return true, nil
	}
	var resp auditResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		r.failChapter(n, total, fmt.Sprintf("chapter %d audit response was invalid JSON: %v", n, err))
		return true, nil
	}
	if !r.recordedResponse {
		r.recordedResponse = true
		if resp.Notice != "" {
			r.merged.Notice = resp.Notice
		}
		if resp.PlanTitle != "" {
			r.merged.PlanTitle = resp.PlanTitle
		}
	}
	if err := validateChapterAudit(resp, n, r.planSHA, r.copySHA); err != nil {
		r.failChapter(n, total, fmt.Sprintf("chapter %d audit response was rejected: %v", n, err))
		return true, nil
	}
	return r.keepChapter(resp, n, total), nil
}
func (r *auditRun) failChapter(n, total int, reason string) {
	r.firstReason = reason
	markAuditUnavailable(&r.merged, r.header, r.copyData, n, total, reason)
}
func (r *auditRun) keepChapter(resp auditResponse, n, total int) bool {
	chapter := resp.Chapters[0]
	if chapter.Findings == nil {
		chapter.Findings = []json.RawMessage{}
	}
	if resp.Status == "complete" {
		r.merged.Chapters = append(r.merged.Chapters, chapter)
		r.merged.Summary.ChaptersAudited++
		r.merged.Summary.Assertions += len(chapter.Findings)
		r.merged.Summary.Skipped += len(chapter.Skipped)
		if r.merged.Provider == "" {
			r.merged.Provider, r.merged.Model = chapter.Provider, chapter.Model
		}
		return false
	}
	r.merged.Chapters = append(r.merged.Chapters, chapter)
	reason := chapter.UnavailableReason
	if reason == "" {
		reason = resp.UnavailableReason
	}
	if reason == "" {
		reason = "the local audit did not complete"
	}
	r.firstReason = reason
	if n < total {
		r.merged.Chapters = append(r.merged.Chapters, unavailableAuditChapters(r.header, r.copyData, n+1, total, "not attempted because the local AI Gateway audit became unavailable")...)
	}
	return true
}
func (r *auditRun) finish(receipt string, out io.Writer) error {
	r.finalizeStatus()
	pretty, err := json.MarshalIndent(r.merged, "", "  ")
	if err != nil {
		return fmt.Errorf("encode audit response: %w", err)
	}
	pretty = append(pretty, '\n')
	if receipt != "" {
		if err := writeNewManuscript(receipt, string(pretty)); err != nil {
			return err
		}
	}
	if _, err := out.Write(pretty); err != nil {
		return err
	}
	if r.merged.Status != "complete" {
		return auditIncomplete(r.merged.Status, r.merged.UnavailableReason)
	}
	return nil
}
func (r *auditRun) finalizeStatus() {
	total := len(r.header.Chapters)
	switch {
	case r.merged.Summary.ChaptersAudited == total:
		r.merged.Status = "complete"
	case r.merged.Summary.ChaptersAudited == 0:
		r.merged.Status = "unavailable"
	default:
		r.merged.Status = "partial"
	}
	if r.merged.Status != "complete" {
		r.merged.UnavailableReason = r.firstReason
		if r.merged.UnavailableReason == "" {
			r.merged.UnavailableReason = "no chapter could be audited"
		}
	}
}

func validateChapterAudit(resp auditResponse, n int, planSHA, copySHA string) error {
	if resp.Workflow != "manuscript-continuity-audit" {
		return fmt.Errorf("unexpected workflow %q", resp.Workflow)
	}
	if resp.PlanSHA256 != planSHA || resp.ManuscriptSHA256 != copySHA {
		return errors.New("plan or manuscript digest does not match the supplied files")
	}
	if !auditContractMatches(resp) {
		return errors.New("response does not satisfy the local-only review contract")
	}
	if resp.Summary.ChaptersRequested != 1 {
		return fmt.Errorf("expected 1 requested chapter, got %d", resp.Summary.ChaptersRequested)
	}
	if len(resp.Chapters) != 1 || resp.Chapters[0].Chapter != n {
		return fmt.Errorf("expected receipt for chapter %d", n)
	}
	if resp.Chapters[0].Title == "" {
		return errors.New("chapter receipt lacks a title")
	}
	return validateAuditStatus(resp)
}
func auditContractMatches(resp auditResponse) bool {
	return resp.Role == "write.default" && resp.LocalOnly && !resp.CPUOnly && !resp.Uploaded && !resp.Stored && !resp.AutomaticApproval && resp.HumanReview == "required" && resp.Decision == "none" && resp.Guarantee == "none"
}
func validateAuditStatus(resp auditResponse) error {
	switch resp.Status {
	case "complete":
		if resp.Chapters[0].Status != "complete" {
			return errors.New("chapter status is not complete")
		}
		if resp.Summary.ChaptersAudited != 1 {
			return errors.New("chapter summary is not complete")
		}
	case "unavailable":
		if resp.Chapters[0].Status != "unavailable" {
			return errors.New("unavailable response lacks an unavailable chapter")
		}
	default:
		return fmt.Errorf("unexpected chapter audit status %q", resp.Status)
	}
	return nil
}

func markAuditUnavailable(merged *auditResponse, header auditPlanHeader, copyData []byte, n, total int, reason string) {
	merged.Chapters = append(merged.Chapters, unavailableAuditChapters(header, copyData, n, n, reason)...)
	if n < total {
		merged.Chapters = append(merged.Chapters, unavailableAuditChapters(header, copyData, n+1, total, "not attempted because the local AI Gateway audit became unavailable")...)
	}
}
func unavailableAuditChapters(header auditPlanHeader, copyData []byte, from, total int, reason string) []auditChapter {
	out := make([]auditChapter, 0, total-from+1)
	for n := from; n <= total; n++ {
		title := header.Chapters[n-1].Title
		out = append(out, auditChapter{
			Chapter: n, Title: title, HeadingLine: auditHeadingLine(string(copyData), title),
			Status: "unavailable", UnavailableReason: reason, Findings: []json.RawMessage{},
		})
	}
	return out
}
func auditHeadingLine(text, title string) int {
	for i, line := range strings.Split(text, "\n") {
		raw := strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(raw, "## ") && strings.TrimSpace(raw[3:]) == title {
			return i + 1
		}
	}
	return 0
}
func auditDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func auditUnavailableTransport(err error) bool {
	var apiErr *cliutil.APIError
	clientError := errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500
	return !clientError || apiErr.StatusCode == 408 || apiErr.StatusCode == 429
}
func readAuditText(path, label string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) || len(data) > 4<<20 {
		return nil, fmt.Errorf("%s must be UTF-8 within 4 MiB", label)
	}
	return data, nil
}
