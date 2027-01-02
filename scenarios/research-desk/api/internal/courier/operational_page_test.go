package courier

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/decisionpage"
	convv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/types/known/structpb"

	"research-desk/internal/home"
)

const operationalEvidenceFixture = `{
  "situation":"The maintenance source returned no current package.",
  "facts":[{"label":"Release records","value":"The last version still depends on an unavailable package."}],
  "limit":"Continue only on the footage collection."
}`

func TestOperationalTemplateUsesThePacketAndRevisesTheSameAsk(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	path := filepath.Join(r.av4Folder(), home.OperationalPageFile)
	r.setItems(t, strings.Replace(items, "decisions/AV4/page.html", "decisions/AV4/"+home.OperationalPageFile, 1))
	r.write(t, path, []byte(operationalEvidenceFixture))
	checks := 0
	r.courier.PageChecker = pageCheckFunc(func(_ context.Context, req decisionpage.Request, html []byte) ([]decisionpage.Finding, error) {
		checks++
		if req.TemplateName != operationalTemplate || len(html) != 0 || req.Packet != filepath.Join(r.av4Folder(), home.BriefFile) {
			t.Fatalf("dry run failed to use the actual outgoing template and packet: %+v", req)
		}
		return nil, nil
	})
	first := r.step(r.pass(t), key)
	if first.Action != ActAsk || !first.Done || len(r.hub.raised) != 1 || checks != 1 {
		t.Fatalf("the operational page did not publish exactly once: %+v", first)
	}
	spec := r.hub.raised[0]
	options := spec.TemplateData["options"].([]any)
	for i, option := range spec.Options {
		row := options[i].(map[string]any)
		if row["key"] != option.Key || row["label"] != option.Label || row["effect"] == "" {
			t.Fatalf("operator cover and page option diverged: %#v, %+v", row, option)
		}
	}
	if spec.TemplateData["recommended"] != "keep" || spec.TemplateData["ifNoAnswer"] != noAnswer {
		t.Fatalf("recommendation or silence changed: %+v", spec.TemplateData)
	}
	event, err := askEvent(spec)
	if err != nil || event.Payload["template_name"] != operationalTemplate || event.Payload["explainer_html"] != nil {
		t.Fatalf("unexpected event: %+v, %v", event, err)
	}
	askID := r.hub.asks[key].ID
	r.pass(t)
	if len(r.hub.raised) != 1 || checks != 1 {
		t.Fatal("the unchanged kit decision was raised or checked again")
	}
	r.write(t, path, []byte(strings.Replace(operationalEvidenceFixture, "unavailable", "retired", 1)))
	if step := r.step(r.pass(t), key); step.Action != ActRefreshAsk || !step.Done {
		t.Fatalf("evidence edit did not revise the open decision: %+v", step)
	}
	if updated := r.hub.asks[key]; updated.ID != askID || updated.Revision != 1 {
		t.Fatalf("evidence edit opened a duplicate or failed to revise: %+v", updated)
	}
	brief := readyBrief("keep", "propose")
	brief = append(brief, []byte("\n## Scope\nOnly collect research footage.\n")...)
	r.write(t, filepath.Join(r.av4Folder(), home.BriefFile), brief)
	if step := r.step(r.pass(t), key); step.Action != ActRefreshAsk || !step.Done {
		t.Fatalf("brief edit did not revise the open decision: %+v", step)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(brief))
	updated := r.hub.asks[key]
	data, err := structpb.NewStruct(updated.TemplateData)
	if err != nil {
		t.Fatal(err)
	}
	readback := askFromProto(&convv1.Ask{Id: askID, TemplateName: updated.TemplateName, TemplateData: data, RevisionCount: updated.Revision, Packet: updated.Packet})
	if readback.Revision != 2 || readback.TemplateData["packetSha256"] != digest || !strings.Contains(inboxAnswer("AV4", &readback), "Hub decision revision: 2\nReviewed packet SHA-256: "+digest) {
		t.Fatalf("readback lost the exact packet revision: %+v", readback)
	}
}

func TestMissingOrMalformedOperationalDataDoesNotFallBack(t *testing.T) {
	r := newRig(t, "desk")
	r.setItems(t, strings.Replace(items, "decisions/AV4/page.html", "decisions/AV4/"+home.OperationalPageFile, 1))
	key := AskPrefix + commission + "/AV4"
	for _, malformed := range []string{"", `{"situation":"A check stalled.","facts":[{}]}`, operationalEvidenceFixture + `{}`} {
		if malformed != "" {
			r.write(t, filepath.Join(r.av4Folder(), home.OperationalPageFile), []byte(malformed))
		}
		step := r.step(r.pass(t), key)
		if step.Action != ActNone || step.Reason != home.ReasonPacketNotReady || !strings.Contains(step.Why, home.OperationalPageFile) || len(r.hub.raised) != 0 {
			t.Fatalf("invalid operational data escaped the packet gate: %+v", step)
		}
	}
}

func TestOperationalPageKeepsAnExistingSilenceDefaultDuringRevision(t *testing.T) {
	r := newRig(t, "desk")
	key := AskPrefix + commission + "/AV4"
	path := filepath.Join(r.av4Folder(), home.OperationalPageFile)
	input := strings.Replace(items, "page.html", home.OperationalPageFile, 1)
	r.setItems(t, strings.Replace(input, "Packet:", "If silent: keep on 2026-11-12\nPacket:", 1))
	r.write(t, path, []byte(operationalEvidenceFixture))
	r.pass(t)
	before := r.hub.raised[0]
	if before.Default != "keep" || !strings.Contains(before.TemplateData["ifNoAnswer"].(string), "12 November 2026") {
		t.Fatalf("the page did not show the Desk's existing silence decision: %+v", before)
	}
	r.clock.Advance(2 * time.Hour)
	r.pass(t)
	if len(r.hub.raised) != 1 {
		t.Fatal("crossing the default lead time altered the open decision")
	}
	r.write(t, path, []byte(strings.Replace(operationalEvidenceFixture, "unavailable", "retired", 1)))
	step := r.step(r.pass(t), key)
	if step.Action != ActRefreshAsk || !step.Done {
		t.Fatalf("the evidence edit should revise the decision: %+v", step)
	}
	after := r.hub.raised[1]
	if !after.RetainDefault || after.Default != "" || after.TemplateData["ifNoAnswer"] != before.TemplateData["ifNoAnswer"] {
		t.Fatalf("the revised page diverged from the active silence default: %+v", after)
	}
}
