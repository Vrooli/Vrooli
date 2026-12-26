package courier

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/decisionpage"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/api-core/schedule"

	"research-desk/internal/home"
	"research-desk/internal/testutil"
	"research-desk/internal/writer"
)

// The courier is tested at its Hub seam: a fake Hub over the testutil archive of real
// research-home excerpts. local-models-w1-20261111 is a real prepared packet; each test
// gives its STATE.md the contract's needs-you items.

const items = `
## Needs you

### AV4 — narration voice choice
Keep or propose.
Recommended: keep — Keep the current voice and continue AV5–AV7.
Options: keep — Keep the current voice; propose — Ask for a blind voice comparison.
Packet: decisions/AV4/BRIEF.md
Explainer: decisions/AV4/page.html

### AV5 — Rights of the pose checkpoint
No recommendation line yet.
`

const commission = "local-models-w1-20261111"

// fakeHub stands in for Vrooli Events plus Notification Hub: a published
// ask or notice becomes a Hub record, read back by its key.
type fakeHub struct {
	asks map[string]*Ask
	// older holds asks the Hub kept besides the one in asks for a key: an ask
	// raised before asks carried a subject key stays open next to its replacement.
	older []*Ask
	// unkeyed is the ids of asks raised without a subject key: a request
	// does not update them, it opens a new decision.
	unkeyed map[string]bool
	// withdrawn is the reason given for each ask the courier closed, by ask id.
	withdrawn map[string]string
	notices   map[string]*Notice
	raised    []AskSpec
	sent      []NoticeSpec
	readErr   error
	// noticesErr fails only the read of notices, as a Hub that lets the
	// courier read its asks but not the notifications does.
	noticesErr error
	sendErr    error
	reads      int
	delivered  bool
	clock      *schedule.Fake
}

func (h *fakeHub) Sendable(context.Context) error { return h.sendErr }

func (h *fakeHub) Ask(_ context.Context, spec AskSpec) error {
	h.raised = append(h.raised, spec)
	if keyOf(spec.Question, spec.TechnicalDetails) != spec.Key {
		return errors.New("the technical details do not name the key")
	}
	ref := h.RequestRef(spec)
	if open := h.asks[spec.Key]; open != nil && open.Open() && !h.unkeyed[open.ID] {
		// One open decision per subject: the Hub updates it in place.
		open.RequesterRef = ref
		open.Packet = spec.Packet
		open.TemplateName, open.TemplateData = spec.TemplateName, spec.TemplateData
		open.Revision++
		open.Question, open.BigPicture, open.TechnicalDetails, open.Recommended, open.Options = spec.Question, spec.BigPicture, spec.TechnicalDetails, spec.Recommended, spec.Options
		return nil
	} else if open != nil && open.Open() {
		h.older = append(h.older, open)
	}
	h.asks[spec.Key] = &Ask{
		ID: "ask-" + spec.Key + "-" + ref, Key: spec.Key, State: "pending", RequesterRef: ref, CreatedAt: h.clock.Now(), Deadline: spec.Deadline,
		Question: spec.Question, BigPicture: spec.BigPicture, TechnicalDetails: spec.TechnicalDetails, Recommended: spec.Recommended, Options: spec.Options,
		Packet: spec.Packet, TemplateName: spec.TemplateName, TemplateData: spec.TemplateData, DefaultAnswer: spec.Default,
	}
	return nil
}

func (h *fakeHub) RequestRef(spec AskSpec) string {
	if spec.TemplateName != "" {
		return (&EventHub{}).RequestRef(spec)
	}
	ref := "ref:" + spec.Key + "|" + spec.Question + "|" + spec.BigPicture + "|" + spec.TechnicalDetails + "|" + spec.Recommended
	for _, o := range spec.Options {
		ref += "|" + o.Key + "=" + o.Label
	}
	return ref
}

func (h *fakeHub) Withdraw(_ context.Context, ask Ask, reason string, _ time.Time) error {
	if ask.RequesterRef == "" {
		return errors.New("no request id")
	}
	for _, a := range append([]*Ask{}, append(h.older, mapValues(h.asks)...)...) {
		if a.ID == ask.ID && a.Open() {
			a.State = "withdrawn"
			h.withdrawn[a.ID] = reason
		}
	}
	return nil
}

func mapValues(m map[string]*Ask) []*Ask {
	var out []*Ask
	for _, a := range m {
		out = append(out, a)
	}
	return out
}

// open is how many asks for key are open at the Hub.
func (h *fakeHub) open(key string) int {
	var n int
	for _, a := range append(append([]*Ask{}, h.older...), mapValues(h.asks)...) {
		if a.Key == key && a.Open() {
			n++
		}
	}
	return n
}

func (h *fakeHub) Notify(_ context.Context, spec NoticeSpec) error {
	h.sent = append(h.sent, spec)
	h.notices[spec.Key] = &Notice{ID: "n-" + spec.Key, Key: spec.Key, Delivered: h.delivered, State: "queued"}
	return nil
}

func (h *fakeHub) Asks(_ context.Context, prefix string) ([]Ask, error) {
	h.reads++
	if h.readErr != nil {
		return nil, h.readErr
	}
	var out []Ask
	for key, a := range h.asks {
		if strings.HasPrefix(key, prefix) {
			out = append(out, *a)
		}
	}
	for _, a := range h.older {
		if strings.HasPrefix(a.Key, prefix) {
			out = append(out, *a)
		}
	}
	return out, nil
}

func (h *fakeHub) Notices(context.Context) (map[string]Notice, error) {
	if h.noticesErr != nil {
		return nil, h.noticesErr
	}
	out := map[string]Notice{}
	for k, n := range h.notices {
		out[k] = *n
	}
	return out, nil
}

type rig struct {
	courier  *Courier
	hub      *fakeHub
	research string
	clock    *schedule.Fake
	state    string // the real STATE.md text
}

func newRig(t *testing.T, launchedBy string) *rig {
	t.Helper()
	h := testutil.NewHome(t)
	research := h.Research
	dir := filepath.Join(research, "cohorts", commission)
	state, _ := os.ReadFile(filepath.Join(dir, home.StateFile))
	clock := schedule.NewFake(time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC))
	reader := home.NewReader(home.Config{ResearchDir: research, CodexDir: h.Codex}, home.Deps{Clock: clock, Procs: home.FixedProcs{}})
	w := writer.New(research, h.State, testutil.EntryChars)
	t.Cleanup(func() { w.Close() })
	if launchedBy == "desk" {
		// The desk launches from templates/charter.md, which carries both
		// contract sentences; the real local-models charter predates them.
		f, err := os.OpenFile(filepath.Join(dir, home.CharterFile), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString("\n## Steering\n\n" + home.SteeringSentence + "\n\n## Decisions\n\n" + home.DecisionsSentence + "\n")
		f.Close()
	}
	if launchedBy != "" {
		if _, err := w.WriteLaunch(commission, &home.LaunchRecord{Schema: home.LaunchSchema, CommissionID: commission, LaunchedBy: launchedBy}); err != nil {
			t.Fatal(err)
		}
	}
	hub := &fakeHub{asks: map[string]*Ask{}, unkeyed: map[string]bool{}, withdrawn: map[string]string{}, notices: map[string]*Notice{}, clock: clock}
	r := &rig{
		courier:  &Courier{Reader: reader, Writer: w, Hub: hub, Clock: clock, Logger: log.New(io.Discard, "", 0)},
		hub:      hub,
		research: research,
		clock:    clock,
		state:    string(state),
	}
	r.ready(t, filepath.Join(dir, "decisions", "AV4"), "keep", "propose")
	r.setItems(t, items)
	return r
}

func (r *rig) write(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// readyBrief is a brief a cold executor can run: its premise checked live, and
// what each answer and `other` settles.
func readyBrief(keys ...string) []byte {
	b := "Checked: 2026-11-12 the choice is still open, read in the commission's STATE.md\n\n## On each answer\n\n"
	for _, k := range append(keys, "other") {
		b += "- `" + k + "`: settles it this way.\n"
	}
	return []byte(b)
}

// ready writes a decision's folder, its ready brief and its page, and returns
// the item's lines that name them.
func (r *rig) ready(t *testing.T, folder string, keys ...string) string {
	t.Helper()
	r.write(t, filepath.Join(folder, home.BriefFile), readyBrief(keys...))
	r.write(t, filepath.Join(folder, "page.html"), []byte(page))
	return "Packet: " + filepath.Join(folder, home.BriefFile) + "\nExplainer: " + filepath.Join(folder, "page.html") + "\n"
}

// setItems gives STATE.md the real file's text plus the given items.
func (r *rig) setItems(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.research, "cohorts", commission, home.StateFile), []byte(r.state+text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) pass(t *testing.T) Plan {
	t.Helper()
	plan, err := r.courier.Pass(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Every step says why as a code a client matches on, never as prose
	// alone.
	for _, s := range plan.Steps {
		if s.Reason == "" || s.Why == "" {
			t.Fatalf("a step without its reason code and sentence: %+v", s)
		}
	}
	return plan
}

func (r *rig) operatorFile(t *testing.T) []home.Entry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.research, "cohorts", commission, home.OperatorFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	entries, _ := home.ParseEntries(string(data))
	return entries
}

// [REQ:RD-P0-006]
func TestOldItemsAreNeverSentByDefault(t *testing.T) {
	r := newRig(t, "")
	plan := r.pass(t)
	if len(r.hub.raised)+len(r.hub.sent) != 0 {
		t.Fatalf("with every switch at its default nothing already there is sent: %+v", plan)
	}
	for _, s := range plan.Steps {
		if s.Item.CommissionID == commission && (s.On || !strings.Contains(s.Why, "did not launch")) {
			t.Errorf("%s: a hand-launched commission is off and says how to turn it on: %+v", s.Key, s)
		}
	}
}

// [REQ:RD-P0-006]
func TestDeskLaunchedCommissionAsksAndReadsTheAnswerBack(t *testing.T) {
	r := newRig(t, "desk")
	r.pass(t)
	if len(r.hub.raised) != 1 || r.hub.raised[0].Key != AskPrefix+commission+"/AV4" || r.hub.raised[0].Recommended != "keep" || len(r.hub.raised[0].Options) != 2 {
		t.Fatalf("one ask for AV4 keyed by commission and ID: %+v", r.hub.raised)
	}
	if len(r.hub.sent) != 1 || !strings.HasSuffix(r.hub.sent[0].Key, commission+"/AV5") {
		t.Fatalf("AV5 has no Recommended: line, so it goes as a notice: %+v", r.hub.sent)
	}
	if want := r.clock.Now().Add(openAskWindow); !r.hub.raised[0].Deadline.Equal(want) {
		t.Fatalf("an item without a silence day waits %v from when it appeared, not the Hub's one-day default: %v, want %v", openAskWindow, r.hub.raised[0].Deadline, want)
	}

	// A second pass sends nothing new: the ask and the notice exist.
	r.pass(t)
	if len(r.hub.raised) != 1 || len(r.hub.sent) != 1 {
		t.Fatalf("an existing ask or notice is not sent again: %d asks, %d notices", len(r.hub.raised), len(r.hub.sent))
	}

	// The Hub delivers, then the operator answers "other" on the phone.
	a := r.hub.asks[AskPrefix+commission+"/AV4"]
	a.FirstDelivered = r.clock.Now()
	r.pass(t)
	a.State, a.Answer, a.Note = "answered", "other", "Ask me again after AV6"
	a.AttachmentNotes = []AttachmentNote{{Attachment: "redesign", Path: "regions/settings-nav.json", Note: "Keep the settings link reachable by thumb."}}
	r.clock.Advance(time.Minute)
	r.pass(t)
	entries := r.operatorFile(t)
	if len(entries) != 2 || entries[0].Kind != home.EntryDelivered || entries[1].Kind != home.EntryAnswer || entries[1].Via != home.ViaHub || !strings.HasPrefix(entries[1].Body, "other — Ask me again after AV6") || !strings.Contains(entries[1].Body, `"path":"regions/settings-nav.json"`) || !strings.Contains(entries[1].Body, `"note":"Keep the settings link reachable by thumb."`) {
		t.Fatalf("OPERATOR.md must record the delivery then the Hub answer: %+v", entries)
	}
	r.pass(t)
	if got := r.operatorFile(t); len(got) != 2 {
		t.Fatalf("an answer is recorded once: %+v", got)
	}
}

// answerInDesk records the operator's answer to AV4 in OPERATOR.md, as the desk does.
func (r *rig) answerInDesk(t *testing.T) {
	t.Helper()
	r.clock.Advance(time.Minute)
	if _, err := r.courier.Writer.AppendOperator(commission, home.Entry{At: r.clock.Now(), Kind: home.EntryAnswer, Subject: "AV4", Via: home.ViaDesk, Body: "keep — Keep the current voice"}); err != nil {
		t.Fatal(err)
	}
	r.clock.Advance(time.Minute)
}

func (r *rig) step(plan Plan, key string) Step {
	for _, s := range plan.Steps {
		if s.Key == key {
			return s
		}
	}
	return Step{}
}

// An ask for an item the operator answered in the desk is withdrawn, once,
// with a plain reason; it is never read as an answer.
func TestAnAskForAnItemAnsweredInTheDeskIsWithdrawn(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	r.answerInDesk(t)
	plan := r.pass(t)
	if s := r.step(plan, key); s.Action != ActWithdraw || s.Reason != home.ReasonAnswered || !s.Done {
		t.Fatalf("the ask is withdrawn: %+v", s)
	}
	if a := r.hub.asks[key]; a.State != "withdrawn" || r.hub.withdrawn[a.ID] != withdrawAnswered || r.hub.open(key) != 0 {
		t.Fatalf("the Hub ask closes with the reason: %+v %v", a, r.hub.withdrawn)
	}
	if got := r.operatorFile(t); len(got) != 1 || got[0].Via != home.ViaDesk {
		t.Fatalf("a withdrawal is not an answer; only the desk's own answer is in OPERATOR.md: %+v", got)
	}
	if s := r.step(r.pass(t), key); s.Action != ActNone || strings.Contains(s.Why, "answer it in the desk") {
		t.Fatalf("a closed ask is left alone and the answered item is not asked for again: %+v", s)
	}
	if len(r.hub.withdrawn) != 1 {
		t.Fatalf("withdrawn once: %v", r.hub.withdrawn)
	}
}

// An open ask whose item left the files is withdrawn; one whose files cannot
// be read is kept, because the item may still be there.
func TestAnAskWhoseItemLeftIsWithdrawnButNotWhileFilesAreUnreadable(t *testing.T) {
	r := newRig(t, "desk")
	gone := AskPrefix + commission + "/AV1"
	r.hub.asks[gone] = &Ask{ID: "old", Key: gone, State: "pending", RequesterRef: "ref-old", Deadline: r.clock.Now().Add(time.Hour)}
	plan := r.pass(t)
	if s := r.step(plan, gone); s.Item != nil || s.Action != ActWithdraw || s.Reason != home.ReasonOrphaned || !s.Done {
		t.Fatalf("an ask with no item is withdrawn: %+v", s)
	}
	if r.hub.asks[gone].State != "withdrawn" || r.hub.withdrawn["old"] != withdrawOrphaned {
		t.Fatalf("the Hub ask closes with the reason: %+v %v", r.hub.asks[gone], r.hub.withdrawn)
	}

	// STATE.md cannot be read, so its items are not known to be gone.
	kept := AskPrefix + commission + "/AV4"
	unlock := lock(t, filepath.Join(r.research, "cohorts", commission, home.StateFile))
	defer unlock()
	plan = r.pass(t)
	if s := r.step(plan, kept); s.Action != ActNone || r.hub.asks[kept].State != "pending" || !strings.Contains(s.Why, "cannot be read") {
		t.Fatalf("an ask is kept while its item's files cannot be read: %+v", s)
	}
}

// The Hub offers "other" on every ask. An item that lists it is couriered without it, never held back for it
// (R1; 2026-11-15..20 five asks went unsent).
func TestAnItemListingOtherIsCourieredWithoutIt(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.setItems(t, strings.Replace(items, "propose — Ask for a blind voice comparison.", "propose — Ask for a blind voice comparison; other — Something else.", 1))
	plan := r.pass(t)
	if s := r.step(plan, key); s.Action != ActAsk || !s.Done {
		t.Fatalf("an item listing other is sent: %+v", s)
	}
	if len(r.hub.raised) != 1 {
		t.Fatalf("one ask is raised: %d", len(r.hub.raised))
	}
	for _, o := range r.hub.raised[0].Options {
		if o.Key == "other" {
			t.Fatalf("the desk drops other from the options it sends: %+v", r.hub.raised[0].Options)
		}
	}
	if got := len(r.hub.raised[0].Options); got != 2 {
		t.Fatalf("keep and propose remain: %+v", r.hub.raised[0].Options)
	}
}

// An item's "If silent: <key> on <date>" is the Hub ask's default answer and deadline, so silence applies it,
// and the page says so (R9). A bright line says none, and a day the Hub cannot apply sends no default.
func TestRefreshRequestsRetentionOfAnElapsedDefault(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	withDefault := strings.Replace(items, "Packet: decisions/AV4/BRIEF.md", "If silent: keep on 2026-11-12\nPacket: decisions/AV4/BRIEF.md", 1)
	r.setItems(t, withDefault)
	r.pass(t)
	r.hub.asks[key].DefaultAnswer = "keep"
	r.clock.Advance(16 * time.Hour)
	r.setItems(t, strings.Replace(withDefault, "Keep or propose.", "The evidence changed. Keep or propose.", 1))
	step := r.step(r.pass(t), key)
	if step.Action != ActRefreshAsk || !step.Done {
		t.Fatalf("expected a content refresh: %+v", step)
	}
	spec := r.hub.raised[len(r.hub.raised)-1]
	event, err := askEvent(spec)
	if err != nil || event.Payload["retain_default"] != true || !spec.Deadline.IsZero() || spec.Default != "" {
		t.Fatalf("refresh must preserve the elapsed default without submitting another deadline: %+v %v", spec, err)
	}
}

func TestMatchingHubDefaultIsRecordedWithItsAttribution(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.setItems(t, strings.Replace(items, "Packet: decisions/AV4/BRIEF.md", "If silent: keep on 2026-12-01\nPacket: decisions/AV4/BRIEF.md", 1))
	r.pass(t)
	a := r.hub.asks[key]
	a.State, a.Answer = "defaulted", "propose"
	r.pass(t)
	if entries := r.operatorFile(t); len(entries) != 0 {
		t.Fatalf("a default that differs from the source choice must not be copied: %+v", entries)
	}
	a.Answer = "keep"
	r.pass(t)
	r.pass(t)
	entries := r.operatorFile(t)
	if len(entries) != 1 || entries[0].Via != home.ViaHub || !strings.Contains(entries[0].Body, "Notification Hub applied the recorded default.") {
		t.Fatalf("the default should be attributed and recorded once: %+v", entries)
	}
}

func TestAnItemsSilenceDefaultReachesTheHubAsk(t *testing.T) {
	cases := []struct {
		name, line, want string
		deadline         time.Time
	}{
		{"a default on a date", "If silent: keep on 2026-12-01\n", "keep", time.Date(2026, 12, 1, 23, 59, 59, 0, time.UTC)},
		{"a trailing reason", "If silent: propose on 2026-12-01 — the proposal costs nothing\n", "propose", time.Date(2026, 12, 1, 23, 59, 59, 0, time.UTC)},
		// With nothing applied on silence the ask stays open a full window from when the item appeared
		// (the rig's clock, 2026-11-12 09:00), never the Hub's one-day default.
		{"a bright line says none", "If silent: none — silence never approves\n", "", time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)},
		{"no line", "", "", time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)},
		// A stated day holds the ask open until then even when the Hub cannot apply its default.
		{"a key the item does not offer", "If silent: drop on 2026-12-01\n", "", time.Date(2026, 12, 1, 23, 59, 59, 0, time.UTC)},
		{"a day that has passed", "If silent: keep on 2026-11-11\n", "", time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "desk")
			r.setItems(t, strings.Replace(items, "Packet: decisions/AV4/BRIEF.md", c.line+"Packet: decisions/AV4/BRIEF.md", 1))
			r.pass(t)
			if len(r.hub.raised) != 1 {
				t.Fatalf("one ask is raised: %d", len(r.hub.raised))
			}
			spec := r.hub.raised[0]
			if spec.Default != c.want || !spec.Deadline.Equal(c.deadline) {
				t.Fatalf("default %q deadline %v; want %q %v", spec.Default, spec.Deadline, c.want, c.deadline)
			}
			facts, err := askFacts(spec)
			if err != nil || facts.DefaultAnswer != c.want || facts.Reversible != (c.want != "") || !facts.Deadline.Equal(c.deadline) {
				t.Fatalf("the Hub ask carries it as a reversible default: %+v %v", facts, err)
			}
		})
	}
}

func TestThePageSaysWhatSilenceDoes(t *testing.T) {
	items, _ := home.ParseNeedsYou("## Needs you\n### AV4 — Pick\nIf silent: keep on 2026-12-01\nOptions: keep — Keep it; drop — Drop it\n", "Needs you", "STATE.md")
	now := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	if got := ifNoAnswer(items[0], now); !strings.Contains(got, `"Keep it" is chosen for you at the end of 1 December 2026`) {
		t.Fatalf("the page names the default and its day: %q", got)
	}
	if got := ifNoAnswer(items[0], now.AddDate(0, 0, 30)); got != noAnswer {
		t.Fatalf("a day that has passed chooses nothing: %q", got)
	}
}

// An item whose text changed while its ask was open updates that ask: the Hub
// keeps one open decision for it. A closed ask is never raised again.
type pageCheckFunc func(context.Context, decisionpage.Request, []byte) ([]decisionpage.Finding, error)

func (f pageCheckFunc) Check(ctx context.Context, request decisionpage.Request, html []byte) ([]decisionpage.Finding, error) {
	return f(ctx, request, html)
}

func TestCourierHoldsABlockedPageBeforePublishing(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.courier.PageChecker = pageCheckFunc(func(_ context.Context, request decisionpage.Request, html []byte) ([]decisionpage.Finding, error) {
		if strings.Contains(request.Question, "narration voice") && !strings.Contains(string(html), "Recorded verification") {
			if len(html) == 0 {
				t.Fatal("the check must receive the outgoing HTML")
			}
			return []decisionpage.Finding{{Code: "explainer_restates", Severity: "blocking", Message: "The page repeats the cover."}}, nil
		}
		return nil, nil
	})

	step := r.step(r.pass(t), key)
	if step.Action != ActNone || step.Reason != home.ReasonPacketNotReady || !strings.Contains(step.Why, "explainer_restates") || r.hub.open(key) != 0 {
		t.Fatalf("the blocked page must reach the source owner's plan without publishing: %+v", step)
	}

	r.withExplainer(t, "decisions/AV4/page.html", "<!doctype html><html><body><p>Recorded verification: the maintained target is still unavailable.</p></body></html>")
	r.clock.Advance(time.Minute)
	step = r.step(r.pass(t), key)
	if step.Action != ActAsk || !step.Done || r.hub.open(key) != 1 {
		t.Fatalf("the corrected page should publish exactly one open ask: %+v", step)
	}
}

func TestAnOpenAskReturnsReadinessFeedbackBeforeTheNextRefresh(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	ask := r.hub.asks[key]
	ask.QualityGrade = "needs_work"
	ask.QualitySummary = "The explainer repeats the decision cover."

	step := r.step(r.pass(t), key)
	if step.Action != ActNone || !strings.Contains(step.Why, ask.QualitySummary) || len(r.hub.raised) != 1 {
		t.Fatalf("the source owner should see the finding without another ask: %+v", step)
	}
}

func TestAChangedItemUpdatesItsOpenAsk(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	r.pass(t)
	if len(r.hub.raised) != 1 {
		t.Fatalf("an unchanged item is raised once: %d", len(r.hub.raised))
	}
	r.setItems(t, strings.Replace(items, "narration voice choice", "narration voice choice (revised)", 1))
	r.clock.Advance(time.Minute)
	plan := r.pass(t)
	if s := r.step(plan, key); s.Action != ActRefreshAsk || !s.Done {
		t.Fatalf("the changed item is raised again: %+v", s)
	}
	if len(r.hub.raised) != 2 || !strings.Contains(r.hub.raised[1].Question, "(revised)") || r.hub.open(key) != 1 || len(r.hub.older) != 0 {
		t.Fatalf("one open ask carries the new text: raised %+v open %d older %d", r.hub.raised, r.hub.open(key), len(r.hub.older))
	}
	r.pass(t)
	if len(r.hub.raised) != 2 {
		t.Fatalf("the updated ask is current, so it is not raised again: %d", len(r.hub.raised))
	}

	// The operator dismissed it: the desk does not raise it again.
	r.hub.asks[key].State = "dismissed"
	r.setItems(t, strings.Replace(items, "narration voice choice", "narration voice choice (revised twice)", 1))
	r.pass(t)
	if len(r.hub.raised) != 2 {
		t.Fatalf("a dismissed ask stays closed: %d", len(r.hub.raised))
	}
}

func TestOpenAskIsWithdrawnWhenRecommendationStopsBeingActionable(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	if r.hub.open(key) != 1 {
		t.Fatalf("the valid recommendation opens one ask: %d", r.hub.open(key))
	}

	// Removing the recommendation changes the item from a decision to a notice.
	// The old decision must close; it must not be refreshed with a nil choice.
	r.setItems(t, strings.Replace(items, "Recommended: keep — Keep the current voice and continue AV5–AV7.\n", "", 1))
	r.clock.Advance(time.Minute)
	step := r.step(r.pass(t), key)
	if step.Action != ActWithdraw || !step.Done || step.Reason != home.ReasonNoRecommendation || r.hub.open(key) != 0 {
		t.Fatalf("the stale decision is withdrawn after it stops being actionable: %+v open=%d", step, r.hub.open(key))
	}

	plan := r.pass(t)
	noticeSent := false
	for _, planned := range plan.Steps {
		if planned.Item != nil && planned.Item.Item.ID == "AV4" && planned.Action == ActNotice && planned.Done {
			noticeSent = true
		}
	}
	if !noticeSent {
		t.Fatalf("the item is delivered as a notice after its old ask closes: %+v", plan.Steps)
	}
}

// An ask raised before asks carried a subject key and still saying what its
// item says is left alone, not raised again (that would page the operator twice
// for nothing); it is withdrawn by its request id when the item is answered.
// When its item changes it is replaced by a keyed ask, and the old one is
// withdrawn, so the operator is left with one open decision.
func TestAnAskRaisedBeforeSubjectKeysIsClosedWhenItsItemIsAnsweredOrReplacedWhenItChanges(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	old := r.hub.asks[key]
	old.ID, old.RequesterRef = "legacy-ask", "event-id-before-subject-keys"
	r.hub.unkeyed[old.ID] = true
	r.clock.Advance(time.Minute)

	if s := r.step(r.pass(t), key); s.Action != ActNone || len(r.hub.raised) != 1 {
		t.Fatalf("an unchanged legacy ask is left alone: %+v, %d raised", s, len(r.hub.raised))
	}

	// The item changes: the keyed ask opens next to it, then the legacy one closes.
	r.setItems(t, strings.Replace(items, "narration voice choice", "narration voice choice (revised)", 1))
	if s := r.step(r.pass(t), key); s.Action != ActRefreshAsk {
		t.Fatalf("the changed item is raised again with its subject key: %+v", s)
	}
	if r.hub.open(key) != 2 {
		t.Fatalf("until the next pass the old and the new ask are both open: %d", r.hub.open(key))
	}
	var closed bool
	for _, s := range r.pass(t).Steps {
		closed = closed || (s.Key == key && s.Item == nil && s.Action == ActWithdraw && s.Done)
	}
	if !closed || old.State != "withdrawn" || r.hub.withdrawn[old.ID] != withdrawDuplicate {
		t.Fatalf("the old ask is withdrawn as replaced: %+v %v", old, r.hub.withdrawn)
	}
	if r.hub.open(key) != 1 || r.hub.asks[key].State != "pending" {
		t.Fatalf("one open ask is left, the new one: %d", r.hub.open(key))
	}
	raised := len(r.hub.raised)
	r.pass(t)
	if len(r.hub.raised) != raised || len(r.hub.withdrawn) != 1 {
		t.Fatalf("the next pass is quiet: %d raised, %v", len(r.hub.raised), r.hub.withdrawn)
	}
}

// A legacy ask is closed by its request id when its item is answered in the desk.
func TestALegacyAskIsWithdrawnWhenItsItemIsAnswered(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	old := r.hub.asks[key]
	old.RequesterRef = "event-id-before-subject-keys"
	r.hub.unkeyed[old.ID] = true
	r.answerInDesk(t)
	r.pass(t)
	if old.State != "withdrawn" || r.hub.withdrawn[old.ID] != withdrawAnswered {
		t.Fatalf("the legacy ask closes: %+v %v", old, r.hub.withdrawn)
	}
}

// Only the desk withdraws an ask (its item left the files, or was answered in the desk). A withdrawn ask is no
// answer and no reason to hold the item back: an item that is back and unanswered is raised again, never called an
// "ID reused" (four live asks sat undelivered for that on 2026-11-20). The operator's own refusal, dismissed, stays closed.
func TestAnItemBackAfterItsAskWasWithdrawnIsRaisedAgain(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	r.hub.asks[key].State = "withdrawn"
	r.hub.asks[key].CreatedAt = r.clock.Now().Add(-48 * time.Hour) // before the item's first sighting, as after a move
	raised := len(r.hub.raised)
	plan := r.pass(t)
	s := r.step(plan, key)
	if s.Action != ActAsk || s.Reused || len(r.hub.raised) != raised+1 || len(r.operatorFile(t)) != 0 {
		t.Fatalf("a withdrawn ask leaves the item to be asked again, with nothing recorded as an answer: %+v", s)
	}
}

func TestAnswerInTheHubAfterADeskAnswerIsIgnored(t *testing.T) {
	r := newRig(t, "desk")
	r.pass(t)
	if _, err := r.courier.Writer.AppendOperator(commission, home.Entry{At: r.clock.Now().Add(time.Minute), Kind: home.EntryAnswer, Subject: "AV4", Via: home.ViaDesk, Body: "keep — Keep the current voice"}); err != nil {
		t.Fatal(err)
	}
	a := r.hub.asks[AskPrefix+commission+"/AV4"]
	a.State, a.Answer = "answered", "propose"
	r.clock.Advance(time.Minute)
	r.pass(t)
	var answers int
	for _, e := range r.operatorFile(t) {
		if e.Kind == home.EntryAnswer {
			answers++
		}
	}
	if answers != 1 {
		t.Fatalf("the desk answer stands; the later Hub answer is not recorded: %d answers", answers)
	}
}

func TestNoEventRouteSendsNothingAndSaysWhy(t *testing.T) {
	r := newRig(t, "desk")
	r.hub.sendErr = errors.New("vrooli-events is not reachable, so nothing can be sent: not running")
	plan := r.pass(t)
	if len(r.hub.raised)+len(r.hub.sent) != 0 || plan.HubRead == nil {
		t.Fatal("with no route to the Hub nothing is sent")
	}
	for _, s := range plan.Steps {
		if s.Item.CommissionID == commission && s.On && !strings.Contains(s.Why, "vrooli-events is not reachable") {
			t.Errorf("%s says why it was not sent: %q", s.Key, s.Why)
		}
	}
}

func TestInvalidRecommendationIsContainedAndCorrectedItemRetriesAsAsk(t *testing.T) {
	r := newRig(t, "desk")
	broken := strings.Replace(items, "Recommended: keep — Keep the current voice and continue AV5–AV7.", "Recommended: maybe — Choose an unoffered route.", 1)
	r.setItems(t, broken)

	plan := r.pass(t)
	if len(r.hub.raised) != 0 {
		t.Fatalf("an unoffered recommendation must never reach the Hub as a decision; asks=%d", len(r.hub.raised))
	}
	var contained *Step
	for i := range plan.Steps {
		if plan.Steps[i].Item != nil && plan.Steps[i].Item.Item.ID == "AV4" {
			contained = &plan.Steps[i]
			break
		}
	}
	if contained == nil || contained.Action != ActNotice || !contained.Done || contained.Reason != home.ReasonNoRecommendation {
		t.Fatalf("invalid item was not contained with an actionable reason: %+v", contained)
	}
	if _, ok := r.hub.notices[NoticePrefix+commission+"/AV4"]; !ok {
		t.Fatalf("the contained item did not produce its own notice: %+v", r.hub.sent)
	}
	for _, notice := range r.hub.sent {
		if notice.Key == NoticePrefix+commission+"/AV4" && (!strings.Contains(notice.Body, "No answer has been recorded") || !strings.Contains(notice.Body, "correct the Recommended or Options line") || !strings.Contains(notice.Body, "sent again")) {
			t.Fatalf("containment notice must say what happened, the consequence, and the repair action: %q", notice.Body)
		}
	}

	r.setItems(t, items)
	plan = r.pass(t)
	if len(r.hub.raised) != 1 {
		t.Fatalf("after its recommendation is repaired, the item must retry as one ask; asks=%d", len(r.hub.raised))
	}
	for _, step := range plan.Steps {
		if step.Item != nil && step.Item.Item.ID == "AV4" && step.Action == ActAsk && step.Done {
			return
		}
	}
	t.Fatalf("repaired item did not complete an ask: %+v", plan.Steps)
}

func TestHubRefusalSendsNothingAndSaysWhy(t *testing.T) {
	r := newRig(t, "desk")
	r.hub.readErr = errors.New("unauthenticated: verified identity required")
	plan := r.pass(t)
	if len(r.hub.raised)+len(r.hub.sent) != 0 || plan.HubRead == nil {
		t.Fatal("without a Hub read-back nothing is sent")
	}
	for _, s := range plan.Steps {
		if s.Item.CommissionID == commission && !strings.Contains(s.Why, "unauthenticated") {
			t.Errorf("%s says why it was not sent: %q", s.Key, s.Why)
		}
	}
}

// The Hub restarted on 2026-12-10 11:55 with notification reads limited to
// verified identities; the desk's ask-reader reads asks but not notifications.
// The decisions the operator waits for must still go out; only notices wait.
func TestNoticesUnreadableHoldsOnlyNoticesNotDecisions(t *testing.T) {
	r := newRig(t, "desk")
	r.hub.noticesErr = errors.New("notification-hub List: unauthenticated: verified owner or agent identity is required to read notifications")
	plan := r.pass(t)
	if plan.HubRead != nil || plan.NoticesRead == nil {
		t.Fatalf("asks were read, notices were not: HubRead %v, NoticesRead %v", plan.HubRead, plan.NoticesRead)
	}
	if len(r.hub.raised) == 0 || len(r.hub.sent) != 0 {
		t.Fatalf("decisions go out and notices are held: %d asks raised, %d notices sent", len(r.hub.raised), len(r.hub.sent))
	}
	var held bool
	for _, s := range plan.Steps {
		if s.Item != nil && s.Item.Item.ID == "AV5" && s.Action == ActNone && strings.Contains(s.Why, "unauthenticated") {
			held = true
		}
	}
	if !held {
		t.Error("the held notice says why")
	}
	if ok, said := r.courier.Health().Say(); ok || !strings.Contains(said, "notices are held") || !strings.Contains(said, "decisions are still delivered") {
		t.Errorf("health names the held notices: %v %q", ok, said)
	}
}

func TestNoticeDeliveryIsRecordedOnce(t *testing.T) {
	r := newRig(t, "desk")
	r.hub.delivered = true
	r.pass(t)
	r.pass(t)
	r.pass(t)
	var delivered int
	for _, e := range r.operatorFile(t) {
		if e.Kind == home.EntryDelivered && e.Subject == "AV5" {
			delivered++
		}
	}
	if delivered != 1 || len(r.hub.sent) != 1 {
		t.Fatalf("a delivered notice is recorded once, from the Hub's read-back, and not sent again: %d entries, %d sends", delivered, len(r.hub.sent))
	}
}

func TestSwitches(t *testing.T) {
	r := newRig(t, "desk")
	if _, err := r.courier.Set(context.Background(), commission, false); err != nil {
		t.Fatal(err)
	}
	r.pass(t)
	if len(r.hub.raised)+len(r.hub.sent) != 0 {
		t.Fatal("the operator's off wins over the desk-launch default")
	}
	sw, _ := r.courier.Switches()
	if sw.Global.On || sw.Commissions[commission].On {
		t.Errorf("switches: %+v", sw)
	}
}

// Turning the courier on never sends an item that was already there.
func TestTurningTheCourierOnNeverSendsTheItemsAlreadyThere(t *testing.T) {
	r := newRig(t, "")
	ctx := context.Background()
	if _, err := r.courier.Set(ctx, commission, true); err != nil {
		t.Fatal(err)
	}
	if _, err := r.courier.Set(ctx, "", true); err != nil {
		t.Fatal(err)
	}
	r.pass(t)
	r.clock.Advance(SchedulerGrace)
	plan := r.pass(t)
	if len(r.hub.raised)+len(r.hub.sent) != 0 {
		t.Fatalf("items present when the switches turned on were sent: %+v %+v", r.hub.raised, r.hub.sent)
	}
	for _, s := range plan.Steps {
		if s.Item != nil && s.Delivery != home.DeliverNone && !strings.Contains(s.Why, "already there when the courier was turned on") {
			t.Errorf("%s does not say why it stays unsent: %q", s.Key, s.Why)
		}
	}

	r.setItems(t, items+"\n### AV6 — A question that came later\nRecommended: go — Go ahead.\n")
	r.pass(t)
	r.clock.Advance(SchedulerGrace)
	r.pass(t)
	if len(r.hub.sent) != 1 || !strings.HasSuffix(r.hub.sent[0].Key, commission+"/AV6") {
		t.Fatalf("only the item that appeared after the switch is sent: %+v", r.hub.sent)
	}
}

// A scheduler's `Delivered:` line stops the desk from sending an item, not
// from keeping its own open ask current: the line itself changes nothing the
// operator reads, and a changed item still updates the ask in place.
func TestAScheduledDeliveryStillKeepsTheOpenAskCurrent(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	r.pass(t)
	delivered := strings.Replace(items, "Keep or propose.\n", "Keep or propose.\nDelivered: hub 2026-11-12T09:00:00Z\n", 1)
	r.setItems(t, delivered)
	r.clock.Advance(time.Minute)
	if s := r.step(r.pass(t), key); s.Action != ActNone || len(r.hub.raised) != 1 {
		t.Fatalf("a Delivered: line alone does not change the ask: %+v raised %d", s, len(r.hub.raised))
	}
	r.setItems(t, strings.Replace(delivered, "narration voice choice", "Keep the current narration voice?", 1))
	r.clock.Advance(time.Minute)
	if s := r.step(r.pass(t), key); s.Action != ActRefreshAsk || !s.Done {
		t.Fatalf("the changed item updates its ask though its scheduler delivered it: %+v", s)
	}
	if r.hub.open(key) != 1 || r.hub.asks[key].Question != "Keep the current narration voice?" {
		t.Fatalf("one open ask carries the new question: %+v", r.hub.asks[key])
	}
}

func TestAnOlderCharterIsLeftToItsSchedulerForTwoHours(t *testing.T) {
	r := newRig(t, "")
	r.setItems(t, "")
	if _, err := r.courier.Set(context.Background(), commission, true); err != nil {
		t.Fatal(err)
	}
	// The items appear after the switch was turned on.
	r.clock.Advance(time.Minute)
	r.setItems(t, items)
	plan := r.pass(t)
	if len(r.hub.raised)+len(r.hub.sent) != 0 {
		t.Fatal("the real local-models charter has no Decisions sentence: its scheduler delivers first")
	}
	for _, s := range plan.Steps {
		if s.Item != nil && s.Item.CommissionID == commission && !strings.Contains(s.Why, "Delivered:") {
			t.Errorf("%s says what it waits for: %q", s.Key, s.Why)
		}
	}
	r.clock.Advance(SchedulerGrace - time.Minute)
	r.pass(t)
	if len(r.hub.sent) != 0 {
		t.Fatal("the wait counts from the first pass that saw the item")
	}
	r.clock.Advance(time.Minute)
	r.pass(t)
	if len(r.hub.raised) != 0 || len(r.hub.sent) != 2 {
		t.Fatalf("after the grace both go as notices: without the Steering line an answer would not be read: asks %d, notices %d", len(r.hub.raised), len(r.hub.sent))
	}
}

func TestDeliveryTestRaisesOneExpiringAsk(t *testing.T) {
	r := newRig(t, "")
	result, err := r.courier.Test(context.Background(), 0)
	if err != nil || len(r.hub.raised) != 1 || !strings.HasPrefix(result.Key, TestPrefix) || result.Ask.ID == "" {
		t.Fatalf("one test ask, found again by its key: %+v %v", result, err)
	}
	if got := r.hub.raised[0].Deadline; !got.Equal(r.clock.Now().Add(testLifetime)) || !result.Expires.Equal(got) {
		t.Fatalf("the test ask expires on its own: deadline %v, reported %v", got, result.Expires)
	}
	if r.operatorFile(t) != nil {
		t.Error("the test writes nothing into the research home")
	}
}

func TestKeysReadBackFromTheDeskKeyLine(t *testing.T) {
	for _, c := range []struct{ question, technical, want string }{
		{"Choose the off-host backup destination", "Desk key: " + AskPrefix + "free-disk/DB1-OFFHOST-SINK\nPacket: /x", AskPrefix + "free-disk/DB1-OFFHOST-SINK"},
		{"Anything", "Research commission: c\nDesk key: " + TestPrefix + "20261112T010000Z", TestPrefix + "20261112T010000Z"},
		{"Anything", "Desk key: someone-else/x", ""},
		// An ask raised before the desk wrote the line is found by its question.
		{"programme-three-20261111 · VOICE-CHOICE — narration voice", "", AskPrefix + "programme-three-20261111/VOICE-CHOICE"},
		{testQuestion + "20261112T010000Z — no answer needed", "", TestPrefix + "20261112T010000Z"},
		{"Can I extend this window?", "", ""},
		{"a b · c — d", "", ""},
	} {
		if got := keyOf(c.question, c.technical); got != c.want {
			t.Errorf("keyOf(%q, %q) = %q, want %q", c.question, c.technical, got, c.want)
		}
	}
}

// The operator reads an ask cold: the question is the item's title and the
// big picture its prose; the desk's key and IDs are technical details.
func TestAnAskSpeaksPlainlyAndKeepsIDsInTechnicalDetails(t *testing.T) {
	text := `
## Needs you

### DB1-SINK — Choose where off-site backups are kept
Backups now live only on this computer. Pick where an encrypted copy goes.
Recommended: s3 — Use the storage account you already have.
Reason: It is already approved and costs nothing new.
Options: s3 — Use the storage account you already have; host — Use another of your computers
Packet: /home/x/work/DB1-SINK/BRIEF.md
Details: plan F12; evidence runs/r1
Delivered: hub 2026-11-13T00:00:00Z
`
	items, _ := home.ParseNeedsYou(text, "Needs you", "/home/x/STATE.md")
	spec := askSpec(&home.FeedItem{Item: items[0], CommissionID: "steward-x"}, AskPrefix+"steward-x/DB1-SINK", Pages{}, time.Now(), time.Now(), nil)
	if spec.Question != "Choose where off-site backups are kept" || spec.Subject != spec.Question {
		t.Fatalf("the question is the title alone: %q / %q", spec.Question, spec.Subject)
	}
	if spec.BigPicture != "Backups now live only on this computer. Pick where an encrypted copy goes." {
		t.Fatalf("the big picture is the prose without field lines: %q", spec.BigPicture)
	}
	if spec.Reason != "It is already approved and costs nothing new." {
		t.Fatalf("a Reason: line is the recommendation reason: %q", spec.Reason)
	}
	if facts, err := askFacts(spec); err != nil || len(operatordecision.CoverProblems(facts)) > 0 {
		t.Fatalf("a cold reader cannot parse the cover: %v %v", err, operatordecision.CoverProblems(facts))
	}
	for _, want := range []string{"Desk key: " + AskPrefix + "steward-x/DB1-SINK", "Research commission: steward-x", "Needs-you item: DB1-SINK", "Details: plan F12; evidence runs/r1"} {
		if !strings.Contains(spec.TechnicalDetails, want) {
			t.Errorf("technical details lack %q:\n%s", want, spec.TechnicalDetails)
		}
	}
	if strings.Contains(spec.TechnicalDetails, "/home/x/") {
		t.Errorf("technical details expose unreachable host paths: %s", spec.TechnicalDetails)
	}
	if keyOf(spec.Question, spec.TechnicalDetails) != spec.Key {
		t.Fatal("the desk finds the ask again by its technical details")
	}
	if facts, _ := askFacts(spec); facts.Packet != "/home/x/work/DB1-SINK/BRIEF.md" {
		t.Fatalf("the Hub keeps the packet with the ask, as every producer's: %q", facts.Packet)
	}
	items[0].Reason = ""
	if got := askSpec(&home.FeedItem{Item: items[0], CommissionID: "steward-x"}, AskPrefix+"steward-x/DB1-SINK", Pages{}, time.Now(), time.Now(), nil).Reason; got != "Use the storage account you already have." {
		t.Fatalf("without a Reason: line the recommended label explains: %q", got)
	}
}

func TestAskSpecHandlesAnItemWithoutRecommendation(t *testing.T) {
	items, _ := home.ParseNeedsYou(`
## Needs you

### DB1-SINK — Choose where off-site backups are kept
Pick a destination for the encrypted copy.
Options: host — Use another computer
`, "Needs you", "/home/x/STATE.md")
	if len(items) != 1 || items[0].Recommended != nil {
		t.Fatalf("fixture must have one item with no recommendation: %#v", items)
	}
	spec := askSpec(&home.FeedItem{Item: items[0], CommissionID: "steward-x"}, AskPrefix+"steward-x/DB1-SINK", Pages{}, time.Now(), time.Now(), nil)
	if spec.Recommended != "" {
		t.Fatalf("an item without a recommendation has no recommended answer: %q", spec.Recommended)
	}
}

// The courier's health is its real state, and it says when an ask closes.
func TestHealthIsTheLastPassAndSaysWhenAnAskCloses(t *testing.T) {
	if ok, said := (Health{}).Say(); ok || !strings.Contains(said, "no pass yet") {
		t.Fatalf("before the first pass: %v %q", ok, said)
	}
	r := newRig(t, "")
	r.pass(t)
	if ok, said := r.courier.Health().Say(); !ok || !strings.Contains(said, "answers read back") || !strings.Contains(said, "last delivery never") {
		t.Fatalf("the Hub is read every pass, though nothing was sent: %v %q", ok, said)
	}
	r = newRig(t, "desk")
	r.pass(t)
	h := r.courier.Health()
	if ok, said := h.Say(); !ok || h.LastDelivery.IsZero() || h.LastReadBack.IsZero() || !strings.Contains(said, Withdraw) {
		t.Fatalf("after a delivery: %+v %q", h, said)
	}
	// A restarted courier remembers nothing it sent, but a delivery recorded
	// in OPERATOR.md is still a delivery: never "never".
	at := r.clock.Now().Add(-time.Hour).Truncate(time.Second)
	if _, err := r.courier.Writer.AppendOperator(commission, home.Entry{At: at, Kind: home.EntryDelivered, Subject: "DISK-HEADROOM", Via: "desk", Body: "hub notice n-1"}); err != nil {
		t.Fatal(err)
	}
	restarted := &Courier{Reader: r.courier.Reader, Writer: r.courier.Writer, Hub: r.hub, Clock: r.clock, Logger: r.courier.Logger}
	r.pass(t)
	if _, err := restarted.Pass(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ok, said := restarted.Health().Say(); !ok || strings.Contains(said, "last delivery never") || restarted.Health().LastDelivery.Before(at) {
		t.Fatalf("a recorded delivery survives a restart: %q", said)
	}
	r.hub.readErr = errors.New("unauthenticated: verified identity required")
	r.clock.Advance(time.Minute)
	r.pass(t)
	if ok, said := r.courier.Health().Say(); ok || !strings.Contains(said, "unauthenticated") || !strings.Contains(said, "answers last read back "+stamp(h.LastReadBack)) {
		t.Fatalf("a refused read-back: %v %q", ok, said)
	}
}

// An ID the supervisor reuses for a new decision after the earlier one
// was answered is shown as reused, never taken as answered or left unsent.
func TestAReusedIDIsShownNotDelivered(t *testing.T) {
	r := newRig(t, "desk")
	r.pass(t)
	a := r.hub.asks[AskPrefix+commission+"/AV4"]
	a.State, a.Answer = "answered", "keep"
	r.clock.Advance(time.Minute)
	r.pass(t)

	// The supervisor acts on the answer and removes AV4, then later raises a
	// new decision under the same ID.
	r.setItems(t, items[:strings.Index(items, "### AV4")]+items[strings.Index(items, "### AV5"):])
	r.clock.Advance(time.Hour)
	r.pass(t)
	r.setItems(t, items[:strings.Index(items, "### AV4")]+"### AV4 — Licence for the new footage pack\nWhich licence?\nRecommended: cc-by — Use CC-BY only.\nOptions: cc-by — Use CC-BY only; any — Any open licence.\n"+r.ready(t, filepath.Join(r.research, "cohorts", commission, "decisions", "AV4"), "cc-by", "any")+"\n"+items[strings.Index(items, "### AV5"):])
	r.clock.Advance(time.Hour)
	r.pass(t)
	plan := r.pass(t)
	var why string
	var reason home.DeliveryReason
	for _, s := range plan.Steps {
		if s.Item != nil && s.Item.Item.ID == "AV4" {
			why, reason = s.Why, s.Reason
			if s.Action != ActNone || !s.Reused {
				t.Fatalf("a reused ID is not acted on: %+v", s)
			}
		}
	}
	if reason != home.ReasonIDReused || !strings.HasPrefix(why, "ID reused, not delivered: AV4 already has an answer in OPERATOR.md") || strings.Contains(why, "research-desk ") {
		t.Fatalf("why = %q", why)
	}
	if len(r.hub.raised) != 1 {
		t.Fatalf("no ask for the new AV4 while its ID is reused: %d asks", len(r.hub.raised))
	}

	// An answer in the desk after the new item appeared settles it.
	if _, err := r.courier.Writer.AppendOperator(commission, home.Entry{At: r.clock.Now(), Kind: home.EntryAnswer, Subject: "AV4", Via: home.ViaDesk, Body: "cc-by — Use CC-BY only"}); err != nil {
		t.Fatal(err)
	}
	r.clock.Advance(time.Minute)
	for _, s := range r.pass(t).Steps {
		if s.Item != nil && s.Item.Item.ID == "AV4" && strings.HasPrefix(s.Why, "ID reused") {
			t.Fatalf("answered after it appeared: %q", s.Why)
		}
	}
}

// lock makes a file exist but refuse reads until the returned func runs.
func lock(t *testing.T, path string) func() {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	unlock := func() { os.Chmod(path, 0o644) }
	t.Cleanup(unlock)
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("this user reads a file with no permissions (root); cannot test an unreadable file")
	}
	return unlock
}

// [REQ:RD-P0-006]
// While the courier cannot read a commission's answers it sends,
// records and forgets nothing for it, and says why; once readable, a Hub
// answer given meanwhile is recorded once.
func TestNothingIsDeliveredWhileAnswersCannotBeRead(t *testing.T) {
	r := newRig(t, "desk")
	r.pass(t)
	if len(r.hub.raised) != 1 {
		t.Fatalf("AV4 is asked first: %+v", r.hub.raised)
	}
	sightedBefore, _ := os.ReadFile(filepath.Join(r.courier.Writer.StateDir(), SightingsFile))
	operator := filepath.Join(r.research, "cohorts", commission, home.OperatorFile)
	if err := os.WriteFile(operator, []byte("# Operator — "+commission+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unlock := lock(t, operator)
	a := r.hub.asks[AskPrefix+commission+"/AV4"]
	a.State, a.Answer = "answered", "keep"
	r.setItems(t, items+"\n### AV9 — a new item while answers cannot be read\nRecommended: go — Go.\n")
	r.clock.Advance(time.Minute)
	plan := r.pass(t)
	if len(r.hub.raised) != 1 || len(r.hub.sent) != 1 {
		t.Fatalf("nothing new is sent: %d asks, %d notices", len(r.hub.raised), len(r.hub.sent))
	}
	for _, s := range plan.Steps {
		if s.Item != nil && s.Item.CommissionID == commission && (s.Action != ActNone || !strings.Contains(s.Why, "cannot read "+operator)) {
			t.Errorf("%s: %s %q", s.Key, s.Action, s.Why)
		}
	}
	if ok, said := r.courier.Health().Say(); ok || !strings.Contains(said, "cannot read "+operator) {
		t.Errorf("health says it: %v %q", ok, said)
	}
	if _, err := r.courier.Set(context.Background(), commission, true); !errors.Is(err, home.ErrRefused) {
		t.Errorf("turning the switch on needs the items readable: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(r.courier.Writer.StateDir(), SightingsFile)); string(after) != string(sightedBefore) {
		t.Errorf("first sightings are kept, not forgotten:\nbefore %s\nafter  %s", sightedBefore, after)
	}

	unlock()
	r.clock.Advance(time.Minute)
	r.pass(t)
	r.pass(t)
	if entries := r.operatorFile(t); len(entries) != 1 || entries[0].Kind != home.EntryAnswer || entries[0].Subject != "AV4" {
		t.Fatalf("the Hub answer is recorded once when OPERATOR.md is readable again: %+v", entries)
	}
}

// An unreadable STATE.md hides its items; they are not taken as gone,
// so the two-hour wait for an older charter's scheduler runs from when the
// item first appeared, not from when STATE.md could be read again.
func TestAnUnreadableStateIsNotTakenAsNoItems(t *testing.T) {
	r := newRig(t, "")
	if _, err := r.courier.Set(context.Background(), commission, true); err != nil {
		t.Fatal(err)
	}
	r.clock.Advance(time.Minute)
	r.setItems(t, items+"\n### AV9 — a new item\nRecommended: go — Go.\nOptions: go — Go; wait — Wait.\n"+r.ready(t, filepath.Join(r.research, "cohorts", commission, "decisions", "AV9"), "go", "wait"))
	r.pass(t)
	unlock := lock(t, filepath.Join(r.research, "cohorts", commission, home.StateFile))
	r.clock.Advance(time.Hour)
	if plan := r.pass(t); len(plan.Unreadable) != 1 {
		t.Fatalf("the pass names the unreadable STATE.md: %+v", plan.Unreadable)
	}
	unlock()
	r.clock.Advance(SchedulerGrace)
	r.pass(t)
	// The older charter does not read OPERATOR.md, so AV9 goes as a notice.
	if len(r.hub.raised) != 0 || len(r.hub.sent) != 1 || r.hub.sent[0].Key != NoticePrefix+commission+"/AV9" {
		t.Fatalf("AV9 is sent once its scheduler's two hours from first sight are over; AV4 and AV5 were there when the switch was turned on: %+v %+v", r.hub.raised, r.hub.sent)
	}
}

func TestAnItemWaitsUntilAnswered(t *testing.T) {
	answer := &home.Entry{Kind: home.EntryAnswer, Subject: "X"}
	cases := []struct {
		name string
		step Step
		want bool
	}{
		{"no answer, no ask", Step{Item: &home.FeedItem{}}, true},
		{"answered in OPERATOR.md", Step{Item: &home.FeedItem{Answer: answer}}, false},
		{"answered in the Hub", Step{Item: &home.FeedItem{}, Ask: &Ask{State: "answered"}}, false},
		{"ask pending", Step{Item: &home.FeedItem{}, Ask: &Ask{State: "pending"}}, true},
		{"ask expired", Step{Item: &home.FeedItem{}, Ask: &Ask{State: "expired"}}, true},
		{"the answer belongs to an earlier item", Step{Item: &home.FeedItem{Answer: answer}, Reused: true}, true},
		{"an orphaned ask", Step{Ask: &Ask{State: "pending"}}, false},
	}
	for _, tc := range cases {
		if got := tc.step.Waiting(); got != tc.want {
			t.Errorf("%s: waiting = %v", tc.name, got)
		}
	}
}

func TestExpiredAskExplainsTheNextRouteWhileRecordingDelivery(t *testing.T) {
	now := time.Now().UTC()
	feed := home.Feed{Items: []home.FeedItem{{
		Item: home.NeedsYouItem{ID: "AV4"}, CommissionID: commission, Commission: &home.Commission{ID: commission},
	}}}
	for _, c := range []struct {
		answerable bool
		why        string
	}{
		{true, "Hub ask expired; it still takes your answer in Notification Hub, or answer it in the desk"},
		{false, "Hub ask expired; answer it in the desk"},
	} {
		asks := []Ask{{Key: AskPrefix + commission + "/AV4", State: "expired", Answerable: c.answerable, FirstDelivered: now.Add(-time.Hour)}}
		steps := decide(nil, feed, Switches{}, asks, nil, nil, nil, Sightings{}, Pages{}, Owners{}, now)
		if len(steps) != 1 {
			t.Fatalf("expected one step, got %+v", steps)
		}
		step := steps[0]
		if step.Action != ActRecordDelivered || step.Reason != home.ReasonInHub || step.Why != c.why || !step.Waiting() {
			t.Fatalf("answerable=%v: expected to preserve the receipt and say where the expired item is answered, got %+v", c.answerable, step)
		}
	}
}

// The operator answers an item's Hub ask after it expired (SC1-FIRST-OFFER-SCOPE,
// 2026-12-01): the late answer is the item's own and is recorded like any other.
func TestALateHubAnswerToAnExpiredAskIsRecorded(t *testing.T) {
	r := newRig(t, "desk")
	r.setItems(t, "\n## Needs you\n")
	r.pass(t)
	r.clock.Advance(time.Hour)
	r.setItems(t, items)
	r.pass(t)
	key := AskPrefix + commission + "/AV4"
	a := r.hub.asks[key]
	if a == nil || len(r.hub.raised) != 1 {
		t.Fatalf("the item that appeared is asked: %+v", r.hub.raised)
	}

	a.State, a.Answerable = "expired", true
	r.clock.Advance(48 * time.Hour)
	if s := r.step(r.pass(t), key); s.Reused || s.Action != ActNone || !s.Waiting() || !strings.Contains(s.Why, "still takes your answer in Notification Hub") {
		t.Fatalf("an expired ask leaves the item waiting and says the Hub still takes the answer: %+v", s)
	}
	if len(r.hub.raised) != 1 {
		t.Fatalf("an expired ask is not raised again: %d", len(r.hub.raised))
	}

	a.State, a.Answer, a.Answerable, a.AnsweredAt = "answered", "keep", false, r.clock.Now()
	r.clock.Advance(time.Minute)
	if s := r.step(r.pass(t), key); s.Reused || s.Action != ActRecordAnswer || !s.Done {
		t.Fatalf("the late answer is recorded as the item's own: %+v", s)
	}
	entries := r.operatorFile(t)
	if len(entries) != 1 || entries[0].Kind != home.EntryAnswer || entries[0].Via != home.ViaHub || !strings.HasPrefix(entries[0].Body, "keep") {
		t.Fatalf("OPERATOR.md records the late Hub answer: %+v", entries)
	}
}

// The deadline of an item with no usable silence day is fixed by when its ask
// window opened, so every pass sends the same one; it rolls on in whole windows
// rather than fall within the Hub's minimum lead.
func TestAnOpenItemsHubDeadlineIsStableAndAlwaysAhead(t *testing.T) {
	opened := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	item := home.NeedsYouItem{ID: "SC1"}
	for _, now := range []time.Time{opened, opened.Add(time.Hour), opened.Add(openAskWindow - minSilenceLead - time.Minute)} {
		if got := hubDeadline(item, opened, now); !got.Equal(opened.Add(openAskWindow)) {
			t.Fatalf("at %v the deadline is %v, want one window after it opened", now, got)
		}
	}
	late := opened.Add(openAskWindow - time.Hour)
	if got := hubDeadline(item, opened, late); !got.Equal(opened.Add(2 * openAskWindow)) {
		t.Fatalf("a deadline inside the Hub's lead rolls a whole window on: %v", got)
	}
	item.IfSilent = &home.Silence{Key: "hold", On: time.Date(2026, 12, 7, 23, 59, 59, 0, time.UTC)}
	if got := hubDeadline(item, opened, opened); !got.Equal(item.IfSilent.On) {
		t.Fatalf("a stated silence day is the deadline: %v", got)
	}
}
