package domains

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type manuscriptOptions struct {
	plan, key, retry, out, repair, body, recover string
	limit                                        int
	timeout                                      time.Duration
}

type manuscriptSession struct {
	manuscriptOptions
	book     manuscriptPlan
	client   deskClient
	events   *json.Encoder
	seen     map[string]bool
	previous string
	openings []string
}

type chapterRef struct {
	ID         string `json:"id"`
	Generation int    `json:"generation"`
}
type chapterState struct {
	chapterRef
	HeadID, Title, Text string
	Cut                 bool
}
type outlineState struct {
	ID, Title  string
	Generation int
	Pieces     []chapterState
}

var manuscriptConflict = errors.New("manuscript changed outside this workflow; open the project to compare, or use a new key for an independent copy")

func manuscriptCommand(client deskClient, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "audit" {
		return manuscriptAuditCommand(client, args[1:], out)
	}
	if isManuscriptHelp(args) {
		_, err := fmt.Fprintln(out, manuscriptAuditHelp)
		return err
	}
	opt, err := parseManuscriptOptions(args, out)
	if err != nil {
		return err
	}
	if opt.recover != "" {
		return recoverManuscriptPartial(client, opt.recover, opt.out, out)
	}
	if err = opt.loadRepair(); err != nil {
		return err
	}
	p, err := readManuscriptPlan(opt.plan)
	if err != nil {
		return err
	}
	session := manuscriptSession{manuscriptOptions: opt, book: p, client: client, events: json.NewEncoder(out), seen: map[string]bool{}}
	return session.run()
}

func isManuscriptHelp(args []string) bool {
	return len(args) == 1 && slices.Contains([]string{"help", "-h", "--help"}, args[0])
}

func parseManuscriptOptions(args []string, out io.Writer) (manuscriptOptions, error) {
	var opt manuscriptOptions
	fs := newManuscriptFlagSet(&opt, out)
	if err := fs.Parse(args); err != nil {
		return opt, err
	}
	if flagWasSet(fs, "recover") {
		return opt, applyRecoverOptions(fs, &opt)
	}
	if !validManuscriptUsage(fs, opt) {
		return opt, errors.New("use write manuscript --plan FILE --key ID (1–120 bytes) [--limit N] [--timeout 15m] [--retry REQUEST] [--out FILE] or --recover RUN_ID --out NEW_FILE")
	}
	return opt, nil
}

func newManuscriptFlagSet(opt *manuscriptOptions, out io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("write manuscript", flag.ContinueOnError)
	fs.SetOutput(out)
	fs.StringVar(&opt.plan, "plan", "", "private JSON plan")
	fs.StringVar(&opt.key, "key", "", "stable project key")
	fs.StringVar(&opt.out, "out", "", "new Markdown file")
	fs.StringVar(&opt.retry, "retry", "", "paused request identifier")
	fs.StringVar(&opt.repair, "repair", "", "apply a corrected chapter to this request")
	fs.StringVar(&opt.body, "body", "", "path to the complete corrected text")
	fs.StringVar(&opt.recover, "recover", "", "recover accepted partial prose from a failed run into a new file")
	fs.IntVar(&opt.limit, "limit", 0, "new chapters this invocation")
	fs.DurationVar(&opt.timeout, "timeout", 15*time.Minute, "wait per chapter")
	return fs
}

func flagWasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

func inapplicableRecoverFlag(fs *flag.FlagSet) string {
	var bad string
	fs.Visit(func(f *flag.Flag) {
		if f.Name != "recover" && f.Name != "out" {
			bad = f.Name
		}
	})
	return bad
}

func applyRecoverOptions(fs *flag.FlagSet, opt *manuscriptOptions) error {
	if fs.NArg() != 0 || !validDeskID(opt.recover) || !completeFields(opt.out) {
		return errors.New("use write manuscript --recover RUN_ID --out NEW_FILE")
	}
	if bad := inapplicableRecoverFlag(fs); bad != "" {
		return fmt.Errorf("--%s does not apply to --recover", bad)
	}
	opt.recover = strings.TrimSpace(opt.recover)
	return nil
}

func validManuscriptUsage(fs *flag.FlagSet, opt manuscriptOptions) bool {
	return fs.NArg() == 0 && completeFields(opt.plan, opt.key) && len(opt.key) <= 120 && opt.limit >= 0 && opt.timeout > 0
}

func (s *manuscriptSession) call(path string, body any, key string, generation int, result any) error {
	headers := map[string]string{}
	method := "GET"
	if body != nil {
		method = "POST"
	}
	if key != "" {
		headers["Idempotency-Key"] = "manuscript:" + s.key + ":" + key
	}
	if generation > 0 {
		headers["If-Match"] = fmt.Sprintf(`"%d"`, generation)
	}
	data, err := s.client.RequestWithHeaders(method, studioPath+"/"+path, nil, body, headers)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	return json.Unmarshal(data, result)
}

func (s *manuscriptSession) start() (outlineState, error) {
	var original, current outlineState
	body, err := s.book.outline()
	if err != nil {
		return original, err
	}
	if err = s.call("projects", json.RawMessage(body), "outline", 0, &original); err != nil {
		return original, err
	}
	if !validDeskID(original.ID) || len(original.Pieces) != len(s.book.Chapters) {
		return original, errors.New("incomplete project receipt")
	}
	if err = s.events.Encode(map[string]any{"event": "project", "projectId": original.ID, "parts": len(original.Pieces)}); err != nil {
		return original, err
	}
	if err = s.call("projects/"+original.ID, nil, "", 0, &current); err != nil {
		return original, err
	}
	if !original.matches(current) {
		return original, manuscriptConflict
	}
	return original, nil
}

func (o outlineState) matches(current outlineState) bool {
	if o.Generation != current.Generation || o.ID != current.ID || len(o.Pieces) != len(current.Pieces) {
		return false
	}
	for i, p := range current.Pieces {
		base := o.Pieces[i]
		if !validDeskID(p.ID) || p.ID != base.ID || p.Cut || p.Generation > base.Generation+1 || p.Title != base.Title {
			return false
		}
	}
	return true
}

func (s *manuscriptSession) run() error {
	project, err := s.start()
	if err != nil {
		return err
	}
	if err = s.validateTarget(project); err != nil {
		return err
	}
	accepted := 0
	refs := make([]chapterRef, len(project.Pieces))
	for i, p := range project.Pieces {
		if s.limit > 0 && accepted >= s.limit {
			return s.events.Encode(map[string]any{"event": "checkpoint", "next": i + 1, "projectId": project.ID})
		}
		ref, fresh, err := s.chapter(i, p)
		if err != nil {
			return fmt.Errorf("part %d (%s): %w", i+1, p.ID, err)
		}
		refs[i] = ref
		if fresh {
			accepted++
		}
	}
	return s.assemble(project, refs)
}

type manuscriptCopy struct {
	ProjectID, Title string
	Pieces           []struct {
		PieceID, RevisionID, Title, Text string
		Generation                       int
	}
}

func (s *manuscriptSession) assemble(project outlineState, refs []chapterRef) error {
	var result manuscriptCopy
	err := s.call("projects/"+project.ID+"/handback", map[string]any{"pieces": refs}, "handback", project.Generation, &result)
	if err != nil {
		return err
	}
	if err = result.validate(project.ID, refs); err != nil {
		return err
	}
	var text strings.Builder
	words := 0
	fmt.Fprintf(&text, "# %s\n", result.Title)
	for i, p := range result.Pieces {
		words += s.book.bodyWords(i, p.Text)
		fmt.Fprintf(&text, "\n## %s\n\n%s\n", p.Title, p.Text)
	}
	if s.out != "" {
		if err = writeNewManuscript(s.out, text.String()); err != nil {
			return err
		}
	}
	return s.events.Encode(map[string]any{"event": "assembled", "projectId": project.ID, "parts": len(refs), "words": words})
}

func writeNewManuscript(path, body string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func (result manuscriptCopy) validate(id string, refs []chapterRef) error {
	if result.ProjectID != id || len(result.Pieces) != len(refs) {
		return manuscriptConflict
	}
	for i, p := range result.Pieces {
		if p.PieceID != refs[i].ID || p.Generation != refs[i].Generation || p.RevisionID == "" {
			return manuscriptConflict
		}
	}
	return nil
}

func (o *manuscriptOptions) loadRepair() error {
	if o.repair == "" && o.body == "" {
		return nil
	}
	if !validDeskID(o.repair) || o.body == "" || o.retry != "" {
		return errors.New("use --repair REQUEST --body FILE together without --retry")
	}
	data, err := os.ReadFile(o.body)
	if err != nil {
		return err
	}
	if !utf8.Valid(data) || len(data) > 1<<20 {
		return errors.New("expected a UTF-8 chapter within the Studio request limit")
	}
	o.body = strings.TrimSpace(string(data))
	return nil
}

// Resolve an explicit target before admitting any new inference.
func (s *manuscriptSession) validateTarget(project outlineState) error {
	id := s.retry
	if s.repair != "" {
		id = s.repair
	}
	if id == "" {
		return nil
	}
	if !validDeskID(id) {
		return errors.New("invalid request ID")
	}
	var q manuscriptRequest
	if err := s.call("requests/"+id, nil, "", 0, &q); err != nil {
		return err
	}
	for _, p := range project.Pieces {
		if p.ID == q.PieceID {
			return nil
		}
	}
	return errors.New("request does not belong to this manuscript")
}

type manuscriptRecoveryRun struct {
	ID            string   `json:"id"`
	Status        string   `json:"status"`
	AcceptedProse string   `json:"acceptedProse"`
	Drafts        []string `json:"drafts"`
}

func manuscriptRecoveryCommand(runID string) string {
	return "prose-studio write manuscript --recover " + runID + " --out NEW_FILE"
}

func recoverManuscriptPartial(client deskClient, runID, outPath string, out io.Writer) error {
	runID = strings.TrimSpace(runID)
	if !validDeskID(runID) {
		return errors.New("invalid run ID; use write manuscript --recover RUN_ID --out NEW_FILE")
	}
	run, err := fetchRecoveryRun(client, runID)
	if err != nil {
		return err
	}
	prose, err := recoverableProse(run, runID)
	if err != nil {
		return err
	}
	body := partialRecoveryDocument(runID, prose)
	if err = writeNewManuscript(outPath, body); err != nil {
		return fmt.Errorf("write recovery file: %w", err)
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"event":    "recovered",
		"runId":    runID,
		"out":      outPath,
		"bytes":    len(body),
		"words":    len(strings.Fields(prose)),
		"partial":  true,
		"complete": false,
		"notice":   "Partial accepted scene beats only; not a complete chapter; not accepted or published.",
	})
}

func fetchRecoveryRun(client deskClient, runID string) (manuscriptRecoveryRun, error) {
	var run manuscriptRecoveryRun
	data, err := client.RequestWithHeaders("GET", studioPath+"/runs/"+runID, nil, nil, nil)
	if err != nil {
		return run, fmt.Errorf("GET runs/%s: %w", runID, err)
	}
	if err = json.Unmarshal(data, &run); err != nil {
		return run, errors.New("invalid run response")
	}
	if run.ID == "" || run.Status == "" {
		return run, errors.New("invalid run response")
	}
	if run.ID != runID {
		return run, errors.New("invalid run response: run ID does not match")
	}
	return run, nil
}

func recoverableProse(run manuscriptRecoveryRun, runID string) (string, error) {
	switch run.Status {
	case "failed":
	case "queued", "running", "done":
		return "", fmt.Errorf("run %s is %s; only a failed staged chapter preserves recoverable partial prose", runID, run.Status)
	default:
		return "", errors.New("invalid run response")
	}
	if len(run.Drafts) != 0 {
		return "", fmt.Errorf("run %s has completed draft text; refusing partial recovery", runID)
	}
	prose := strings.TrimSpace(run.AcceptedProse)
	if prose == "" {
		return "", fmt.Errorf("run %s has no accepted partial prose to recover", runID)
	}
	if !utf8.ValidString(prose) {
		return "", errors.New("invalid run response: accepted partial prose is not UTF-8")
	}
	return prose, nil
}

func partialRecoveryDocument(runID, prose string) string {
	var body strings.Builder
	body.WriteString("# Recovery copy — partial accepted scene beats (not a complete chapter)\n\n")
	fmt.Fprintf(&body, "Recovered from failed writing run %s.\n\n", runID)
	body.WriteString("This file is recovery material only. It contains accepted prose from earlier scene beats of a failed staged chapter request. It is partial, not a complete chapter, and was not accepted or published as a draft.\n\n")
	body.WriteString("---\n\n")
	body.WriteString(prose)
	if !strings.HasSuffix(prose, "\n") {
		body.WriteString("\n")
	}
	return body.String()
}

func (p manuscriptPlan) bodyWords(index int, body string) int {
	if index == len(p.Chapters)-1 && p.Situation != "novel-chapter" {
		body = strings.TrimSuffix(body, p.publicReferences())
	}
	return len(strings.Fields(body))
}
