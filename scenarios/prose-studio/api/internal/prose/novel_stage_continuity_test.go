package prose

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const novelContinuityFutureEnding = "Tomas Bell closed the shutter and counted the seconds until the bell stopped."

func novelContinuityFixture(part int, title, brief, ending string) (string, string) {
	message := fmt.Sprintf(
		"Write only part %d, %q, of %q for Adult readers. Write 1200 to 1500 words. %s\n"+
			"Finish this part with the following outcome: %s\n"+
			"This is original fiction. Keep the established viewpoint.\n"+
			"Use these exact terms: Mara Quill, Kettle Point\n"+
			"Omit the heading, outline, recap and production notes.\n"+
			"Previous checkpoint: Mara has not left the harbor yet.\n"+
			"Previous ending for continuity only. Continue after it without repeating it:\n%s\n"+
			"Reserve for the following part: The Bell\n",
		part, title, "The Lantern Ferry", brief, ending, novelContinuityFutureEnding)
	context := fmt.Sprintf(
		"Manuscript: The Lantern Ferry\nReader: Adult readers of literary fiction\n"+
			"Purpose: A ferry captain confronts an old light.\n"+
			"Continuity: Consistency ledger. Close third person past tense in Mara Quill's viewpoint; no flashbacks. "+
			"The lighthouse at Kettle Point is a granite tower built 1884. The ferry carries 18 passengers per crossing. "+
			"The plate thickness is 0.40 inch on March 3; the crack width is 0.20 inch on March 9. "+
			"Mara Quill, 51, ferry captain, keeps a brass compass engraved E.Q.; speaks in short declaratives. "+
			"Tomas Bell, the lighthouse keeper, died in 2019. "+
			"On October 9 Mara discovers a cracked lens; on October 12 a storm destroys the north pier; on October 14 she resigns. "+
			"Keep all dates, numbers, names and knowledge sources consistent with this ledger. "+
			"This is original fiction; no real places.\n"+
			"Part %d of 4: %s\n%s\nBy the end establish: %s\nLength: 1200–1500 words.\n"+
			"Include these exact terms: Mara Quill, Kettle Point\n"+
			"Exact closing line: %s\n"+
			"Previous ending for continuity only. Continue after it without repeating it:\n%s\n"+
			"Reserve for the following part: The Bell\n",
		part, title, brief, ending, ending, novelContinuityFutureEnding)
	return message, context
}

func novelContinuityRun(part int, title, brief, ending string) Run {
	message, context := novelContinuityFixture(part, title, brief, ending)
	return Run{Request: Brief{Message: message, Context: context, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
}

func TestNovelContinuityKeepsWorldIdentityAndDropsFutureSpoilers(t *testing.T) {
	brief := "Mara loads the ferry at dawn and checks the 18-passenger limit. She notices the lighthouse lens is intact."
	r := novelContinuityRun(1, "The Crossing", brief, "The bell rang once across the harbor.")
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	got := novelStageContinuity(&r, contract, plan)

	require.Contains(t, got, "Mara Quill")
	require.Contains(t, got, "brass compass")
	require.Contains(t, got, "Kettle Point")
	require.Contains(t, got, "granite tower built 1884")
	require.Contains(t, got, "Tomas Bell")
	require.Contains(t, got, "died in 2019")
	require.Contains(t, got, "viewpoint")
	require.Contains(t, got, "no real places")
	require.NotContains(t, got, "October 9")
	require.NotContains(t, got, "cracked lens")
	require.NotContains(t, got, "October 12")
	require.NotContains(t, got, "destroys the north pier")
	require.NotContains(t, got, "October 14")
	require.NotContains(t, got, "she resigns")
	require.NotContains(t, got, "Tomas Bell closed the shutter")
	require.NotContains(t, got, "ledger")
	require.NotContains(t, got, "0.40")
	require.NotContains(t, got, "0.20")
	require.NotContains(t, got, "March 9")

	// A relevant measurement is carried when the chapter brief states it.
	measureRun := novelContinuityRun(2, "The Measure", "Mara checks the 0.40 inch plate thickness at the tower. The lighthouse lens is intact.", "The ferry left the dock.")
	measureContract := measureRun.novelContract()
	measureWordRange, ok := measureRun.lengthTarget()
	require.True(t, ok)
	measurePlan := buildNovelStagePlan(&measureRun, measureWordRange, measureContract)
	measure := novelStageContinuity(&measureRun, measureContract, measurePlan)
	require.Contains(t, measure, "0.40 inch")
	require.Contains(t, measure, "March 3")
	require.NotContains(t, measure, "0.20 inch")
	require.NotContains(t, measure, "March 9")

	// A later chapter sees its own dated event, but not the later resignation.
	stormBrief := "On October 12 a storm hits Kettle Point and threatens the north pier. Mara holds the ferry at the dock."
	stormRun := novelContinuityRun(2, "The Storm", stormBrief, "The ferry waited.")
	stormContract := stormRun.novelContract()
	stormRange, ok := stormRun.lengthTarget()
	require.True(t, ok)
	stormPlan := buildNovelStagePlan(&stormRun, stormRange, stormContract)
	storm := novelStageContinuity(&stormRun, stormContract, stormPlan)
	require.Contains(t, storm, "October 12")
	require.Contains(t, storm, "destroys the north pier")
	require.Contains(t, storm, "granite tower")
	require.NotContains(t, storm, "October 14")
	require.NotContains(t, storm, "she resigns")
}

func TestNovelStagedContinuityReachesEveryBeatAndRepair(t *testing.T) {
	brief := "Mara loads the ferry at dawn and checks the 18-passenger limit. She notices the lighthouse lens is intact."
	r := novelContinuityRun(1, "The Crossing", brief, "The bell rang once across the harbor.")
	service, _ := newTestService(t)
	g := &novelGateway{replies: []string{
		novelStagingProse("one", 450, "Mara Quill", "Kettle Point"),
		novelStagingProse("two", 450, "Mara Quill", "Kettle Point"),
		novelStagingProse("three", 450, "Mara Quill", "Kettle Point"),
	}}
	service.gateway = g
	s := NewStudio(service)
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	require.NotEmpty(t, g.requests)
	for i, req := range g.requests {
		require.Contains(t, req.Query, "granite tower built 1884", "beat %d query", i)
		require.Contains(t, req.Query, "Mara Quill", "beat %d query", i)
		require.Contains(t, req.Query, "died in 2019", "beat %d query", i)
		require.NotContains(t, req.Query, "cracked lens", "beat %d query", i)
		require.NotContains(t, req.Query, "she resigns", "beat %d query", i)
		require.NotContains(t, req.Query, novelContinuityFutureEnding, "beat %d query", i)
		require.Contains(t, req.Instruction, "never contradict")
	}

	ending := "The bell rang once across the harbor."
	contractRun := novelContinuityRun(1, "The Crossing", brief, ending)
	contract := contractRun.novelContract()
	require.Equal(t, ending, contract.ending)
	body := novelBody([]string{
		"Mara Quill checked the Kettle Point ferry and the granite tower while the harbor lay quiet. " + novelWords(100, "repair"),
		"She listened to the bell and waited at the rail. " + novelWords(80, "close"),
		"The ferry stayed tied to the dock as the light moved over the water.",
		"She closed the log without the fixed line.",
	}, "")
	require.False(t, contract.ok(body))
	g2 := &novelGateway{replies: []string{
		"Mara Quill looked at the Kettle Point water and closed the log. " + novelWords(20, "finish") + " " + ending,
	}}
	service2, _ := newTestService(t)
	service2.gateway = g2
	s2 := NewStudio(service2)
	repaired, changed, err := s2.repairNovelClosing(t.Context(), &contractRun, writingPrompt{role: "write.default"}, body, contract)
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, strings.HasSuffix(repaired, ending))
	require.Len(t, g2.requests, 1)
	require.Contains(t, g2.requests[0].Query, `"continuity"`)
	require.Contains(t, g2.requests[0].Query, "granite tower built 1884")
	require.Contains(t, g2.requests[0].Query, "Mara Quill")
	require.Contains(t, g2.requests[0].Query, "died in 2019")
	require.NotContains(t, g2.requests[0].Query, "cracked lens")
	require.NotContains(t, g2.requests[0].Query, "she resigns")

	// Insertion repair carries the same identifying facts.
	insertRun := novelContinuityRun(1, "The Crossing", brief, "")
	insertContract := insertRun.novelContract()
	insertRange, ok := insertRun.lengthTarget()
	require.True(t, ok)
	insertPlan := buildNovelStagePlan(&insertRun, insertRange, insertContract)
	_ = insertPlan
	insertData, insertRules := novelInsertPrompt(&insertRun, insertContract, insertPlan, body, body, "", 60, 120, 1, "")
	require.Contains(t, insertData, "granite tower built 1884")
	require.Contains(t, insertData, "Mara Quill")
	require.NotContains(t, insertData, "cracked lens")
	require.Contains(t, insertRules, "missing passage")
}

func TestNovelStagedContinuityCompatibilityWithCLIContext(t *testing.T) {
	message := novelStagingMessage(1950, 2450, "")
	context := "Manuscript: Halloway\nContinuity: Consistency ledger. Close third person past tense in Lena Voss's viewpoint; no flashbacks. " +
		"Halloway Swing Bridge is a painted steel truss on the Cedar River. Lena Voss, 44, bridge inspector, carries a brass plumb bob. " +
		"Ultrasonic readings September 30, 2026 are 0.32 to 0.34 inch. A crack measures seven-eighths inch on October 13. " +
		"Keep all dates, numbers, names and knowledge sources consistent with this ledger. No real brands."
	r := Run{Request: Brief{Message: message, Context: context, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	got := novelStageContinuity(&r, contract, plan)
	require.Contains(t, got, "viewpoint")
	require.Contains(t, got, "painted steel truss")
	require.Contains(t, got, "Lena Voss")
	require.Contains(t, got, "brass plumb bob")
	require.NotContains(t, got, "0.32")
	require.NotContains(t, got, "September 30")
	require.NotContains(t, got, "October 13")
	require.NotContains(t, got, "ledger")
	require.NotContains(t, got, "fixed closing line")
	source := novelStageSource(&r, contract, plan, plan.beats[0], "")
	require.NotContains(t, source, "0.32")
	require.NotContains(t, source, "October 13")
}
