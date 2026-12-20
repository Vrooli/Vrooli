package domains

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

type readingDifference struct {
	Reader string `json:"reader"`
	Layout string `json:"layout"`
}
type openingSummary struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Company string `json:"company"`
}
type savedOpening struct {
	openingSummary
	Description string
}
type draftVersion struct {
	text    string
	profile string
	opening *savedOpening
}
type draftComparison struct {
	Matches  bool   `json:"matches"`
	Position int    `json:"position,omitempty"`
	Draft    string `json:"draft,omitempty"`
	Reader   string `json:"reader,omitempty"`
}
type documentReport struct {
	Comparison *draftComparison   `json:"draftComparison,omitempty"`
	Opening    *openingSummary    `json:"opening,omitempty"`
	JobSource  string             `json:"jobSource,omitempty"`
	Header     string             `json:"header,omitempty"`
	Footer     string             `json:"footer,omitempty"`
	Difference *readingDifference `json:"readingDifference,omitempty"`
	File       string             `json:"file"`
	SHA256     string             `json:"sha256"`
	Bytes      int                `json:"bytes"`
	RunID      string             `json:"runId,omitempty"`
	Version    int                `json:"version,omitempty"`
	Analysis   json.RawMessage    `json:"analysis"`
	Resume     json.RawMessage    `json:"resume,omitempty"`
	Match      json.RawMessage    `json:"match,omitempty"`
}

func documentCommand(core *cliapp.ScenarioApp, verb string, args []string) error {
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	machine := cliutil.JSONFlag(fs)
	resume := fs.Bool("resume", false, "use résumé layout and inspect extracted fields")
	jobFile := fs.String("job-file", "", "compare with a UTF-8 job posting")
	var out string
	version := 1
	var wait bool
	var timeout time.Duration
	if verb == "export" {
		fs.BoolVar(&wait, "wait", false, "wait for the writing run without submitting it again")
		fs.DurationVar(&timeout, "timeout", 65*time.Minute, "maximum wait for a queued run")
		fs.StringVar(&out, "out", "", "new .pdf or .docx file")
		fs.IntVar(&version, "version", 1, "draft number, starting at 1")
	}
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("write %s requires one %s", verb, map[string]string{"inspect": "file", "export": "run ID or - for standard input"}[verb])
	}
	input := fs.Arg(0)
	if verb == "inspect" {
		out = input
	}
	format := strings.ToLower(filepath.Ext(out))
	if format != ".pdf" && format != ".docx" {
		return errors.New("choose a .pdf or .docx file")
	}
	if verb == "export" {
		if wait && (input == "-" || timeout <= 0) {
			return errors.New("--wait requires a run ID and a positive timeout")
		}
		if !wait {
			if timeout != 65*time.Minute {
				return errors.New("use --timeout with --wait")
			}
			timeout = 0
		}
		if version < 1 || version > 2 || input == "-" && version != 1 {
			return errors.New("choose an available draft number (1 or 2)")
		}
		if _, err := os.Lstat(out); err == nil {
			return fmt.Errorf("file already exists: %s", out)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	var job string
	if *jobFile != "" {
		data, err := readDocumentFile(*jobFile, 512<<10)
		if err != nil {
			return err
		}
		job = strings.TrimSpace(string(data))
		if !validText(job) {
			return errors.New("use a non-empty UTF-8 job posting")
		}
		*resume = true
	}
	report := documentReport{File: out}
	if job != "" {
		report.JobSource = "file"
	}
	var text string
	var data []byte
	var err error
	if verb == "inspect" {
		data, err = readDocumentFile(input, 20<<20)
	} else {
		if input == "-" {
			raw, e := readBounded(os.Stdin, 1<<20)
			if e != nil {
				return e
			}
			text = string(raw)
		} else {
			draft, err := readVersion(core, input, version, timeout)
			if err != nil {
				return err
			}
			text = draft.text
			report.RunID = input
			report.Version = version
			*resume = *resume || draft.profile == "resume"
			if *resume && job == "" && draft.opening != nil && validText(draft.opening.Description) {
				job = strings.TrimSpace(draft.opening.Description)
				report.Opening = &draft.opening.openingSummary
				report.JobSource = "snapshot"
			}
		}
		if !validText(text) {
			return errors.New("a non-empty UTF-8 draft is required")
		}
		style := "general"
		if *resume {
			style = "resume"
		}
		request := map[string]string{"format": format[1:], "text": text, "style": style, "title": strings.TrimSuffix(filepath.Base(out), filepath.Ext(out))}
		data, err = core.APIClient.WithTimeout(60*time.Second).Request("POST", core.APIPath("/formats/export"), nil, request)
	}
	if err != nil {
		return err
	}
	if !isDocument(data, format) {
		return fmt.Errorf("expected a valid %s document", format)
	}
	report.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	report.Bytes = len(data)
	// Check the exact bytes before publishing the file. Do not repeat the
	// conversion or report editor text in place of a failed extraction.
	if err := report.inspect(core, data, format, *resume, job, text); err != nil {
		return err
	}
	if verb == "export" {
		if err := saveNewDocument(out, data); err != nil {
			return err
		}
	}
	if *machine {
		return cliapp.PrintJSON(os.Stdout, report)
	}
	return report.print(os.Stdout)
}

func validText(text string) bool {
	return utf8.ValidString(text) && strings.TrimSpace(text) != "" && !strings.ContainsRune(text, 0)
}
func readBounded(r io.Reader, max int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
	if int64(len(data)) > max {
		return nil, fmt.Errorf("input exceeds %d bytes", max)
	}
	return data, err
}
func readDocumentFile(path string, max int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBounded(f, max)
}
func isDocument(data []byte, ext string) bool {
	if ext == ".pdf" {
		return bytes.HasPrefix(data, []byte("%PDF-"))
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, entry := range archive.File {
		if entry.Name == "word/document.xml" {
			return true
		}
	}
	return false
}
func readVersion(core *cliapp.ScenarioApp, id string, index int, timeout time.Duration) (draftVersion, error) {
	method, path := studioEndpoint("status", id)
	if path == "" {
		return draftVersion{}, errors.New("invalid writing run ID")
	}
	raw, err := core.Request(method, path, nil, nil)
	if err != nil {
		return draftVersion{}, err
	}
	if timeout > 0 {
		raw, err = waitForWriting(raw, timeout, func(path string) ([]byte, error) { return core.Request("GET", path, nil, nil) })
		if err != nil {
			return draftVersion{}, err
		}
	}
	var run struct {
		ID, Status string
		Drafts     []string
		Situation  struct{ ID, ReaderProfile string }
		Material   struct{ Opening *savedOpening }
		Request    struct{ Situation string }
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		return draftVersion{}, err
	}
	if run.ID != id || run.Status != "done" || index < 1 || index > len(run.Drafts) {
		return draftVersion{}, fmt.Errorf("run %s has no completed draft %d. Check prose-studio write status %s", id, index, id)
	}
	situation := run.Situation.ReaderProfile
	if situation == "" {
		situation = run.Situation.ID
	}
	if situation == "" {
		situation = run.Request.Situation
	}
	return draftVersion{text: run.Drafts[index-1], profile: situation, opening: run.Material.Opening}, nil
}

func (report *documentReport) inspect(core *cliapp.ScenarioApp, data []byte, ext string, resume bool, job, draft string) error {
	var fields map[string]string
	if draft != "" {
		fields = map[string]string{"draft": draft}
	}
	raw, err := cliapp.UploadFile(core, "/formats/import?view=reader", fields, cliapp.UploadedFile{Name: "document" + ext, Reader: bytes.NewReader(data)})
	if err != nil {
		return fmt.Errorf("extract document text: %w", err)
	}
	var extracted struct {
		Comparison     *draftComparison `json:"draftComparison,omitempty"`
		Header, Footer string
		Text           string
		Difference     *readingDifference `json:"readingDifference"`
	}
	if err = json.Unmarshal(raw, &extracted); err != nil || !validText(extracted.Text) {
		return errors.New("no readable text extracted")
	}
	report.Header, report.Footer = extracted.Header, extracted.Footer
	report.Difference = extracted.Difference
	report.Comparison = extracted.Comparison
	body := map[string]string{"text": extracted.Text}
	if resume {
		body["situation"] = "resume"
	}
	// No external detector consent or OCR is inferred from an export.
	report.Analysis, err = core.Request("POST", "/inspection/analyze", nil, body)
	if err != nil {
		return err
	}
	var result struct{ ReaderText string }
	if json.Unmarshal(report.Analysis, &result) != nil || result.ReaderText != strings.TrimSpace(extracted.Text) {
		return errors.New("reader analysis did not match extracted document text")
	}
	if !resume {
		return nil
	}
	report.Resume, err = core.Request("POST", "/inspection/resume/parse", nil, body)
	if err == nil && !json.Valid(report.Resume) {
		return errors.New("invalid résumé review")
	}
	if err != nil || job == "" {
		return err
	}
	report.Match, err = core.Request("POST", "/inspection/resume/match", nil, map[string]string{"resume": extracted.Text, "job": job})
	if err == nil && !json.Valid(report.Match) {
		return errors.New("invalid résumé comparison")
	}
	return err
}

func saveNewDocument(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func (report documentReport) print(w io.Writer) error {
	var analysis readerReview
	if err := json.Unmarshal(report.Analysis, &analysis); err != nil {
		return err
	}
	fmt.Fprintf(w, "%s · %d bytes · %d extracted words\nSHA-256 %s\n", report.File, report.Bytes, analysis.WordCount, report.SHA256)
	if report.Header != "" || report.Footer != "" {
		fmt.Fprintln(w, "Word headers and footers are excluded from this body review. Move essential information into the body.")
		if report.Header != "" {
			fmt.Fprintf(w, "Header · %q\n", report.Header)
		}
		if report.Footer != "" {
			fmt.Fprintf(w, "Footer · %q\n", report.Footer)
		}
	}
	if c := report.Comparison; c != nil {
		if c.Matches {
			fmt.Fprintln(w, "Visible text matches the draft after ignoring whitespace changes and standalone bullets.")
		} else {
			fmt.Fprintf(w, "Check first difference at word %d (empty marks the end).\nDraft · %q\nReader · %q\n", c.Position, c.Draft, c.Reader)
		}
	}
	if report.Difference != nil {
		fmt.Fprintf(w, "PDF reading order differs. Check dates and columns.\nReader · %q\nLayout · %q\n", report.Difference.Reader, report.Difference.Layout)
	}
	analysis.printFindings(w)
	if report.Resume != nil {
		var fields struct {
			Name, Email, Phone string
			Dates, Warnings    []string
		}
		if err := json.Unmarshal(report.Resume, &fields); err != nil {
			return err
		}
		fmt.Fprintf(w, "Extracted name %q · email %q · phone %q · dates %q\n", fields.Name, fields.Email, fields.Phone, fields.Dates)
		for _, warning := range fields.Warnings {
			fmt.Fprintln(w, warning)
		}
	}
	if report.Match != nil {
		if report.Opening != nil {
			fmt.Fprintf(w, "Saved opening · %q at %q\n", report.Opening.Title, report.Opening.Company)
		} else {
			fmt.Fprintln(w, "Compared with supplied job file")
		}
		var match struct {
			Score            int
			Matched, Missing []string
			Limitations      []string
		}
		if err := json.Unmarshal(report.Match, &match); err != nil {
			return err
		}
		if len(match.Matched)+len(match.Missing) == 0 {
			fmt.Fprintln(w, "Recognized skills: none found in the job description; fit is unknown.")
		} else {
			fmt.Fprintf(w, "Recognized job skills mentioned %d%% · mentioned %q · not found %q\n", match.Score, match.Matched, match.Missing)
		}
		for _, note := range match.Limitations {
			fmt.Fprintln(w, note)
		}
	}
	return nil
}
