package prose

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func novelMessageWithOpenings(message string, openings []string) string {
	var b strings.Builder
	b.WriteString("Earlier chapter openings (style memory only; do not copy or continue them):\n")
	for _, opening := range openings {
		b.WriteString("- " + opening + "\n")
	}
	block := b.String()
	for _, marker := range []string{"The final sentence is fixed", "Required response format:"} {
		if i := strings.Index(message, marker); i >= 0 {
			return message[:i] + block + message[i:]
		}
	}
	return message + block
}

func TestNovelOpeningMemoryParsesBoundedPromptWithoutPollutingPlan(t *testing.T) {
	previous := "Walt narrowed his eyes and tapped the circled section on the blueprint with a blunt fingernail while Curtis watched the door and Lena set the brass level on the map."
	message, ending := novelStagingMessageWithPrevious(previous)
	var openings []string
	for i := range 10 {
		openings = append(openings, fmt.Sprintf("Lena pulled the heavy webbing through the D-ring on the safety rail number %d.", i))
	}
	openings[2] = "The heavy humidity of the evening hung in the kitchen, thick enough to make the flour on the counter feel tacky."
	openings[3] = "Priya slammed the heavy binder onto the table, the impact echoing through the small office and jarring the pens in their holders."
	openings[4] = "The heavy boots of Martin Coyle crunched against the grit below the span."
	message = novelMessageWithOpenings(message, openings)
	r := novelTestRun(message)
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	require.Equal(t, previous, plan.previousEnding)
	require.Len(t, plan.openings, novelOpeningMemoryMaxEntries)
	for _, opening := range plan.openings {
		require.LessOrEqual(t, len([]rune(opening)), novelOpeningMemoryMaxRunes)
	}
	joined := strings.Join(plan.actions, " ")
	require.NotContains(t, joined, "Lena pulled")
	require.NotContains(t, joined, "heavy humidity")
	require.Contains(t, joined, "ultrasonic thickness gauge")
	continuity := novelStageContinuity(&r, contract, plan)
	require.NotContains(t, continuity, "Lena pulled")
	require.NotContains(t, continuity, "heavy humidity")
	require.True(t, strings.HasSuffix(plan.closing, ending))

	guidance := novelOpeningGuidance(plan.openings)
	require.Contains(t, guidance, "Cross-chapter opening memory")
	require.Contains(t, guidance, "Detected recurring opening constructions")
	require.Contains(t, guidance, `repeated opening phrase "lena pulled the" (5)`)
	require.Contains(t, guidance, `repeated opening stem "lena pulled" (5)`)
	require.Contains(t, guidance, "words repeated near opening (not banned)")
	require.Contains(t, guidance, "does not ban words elsewhere")
	require.NotContains(t, guidance, "past-tense action verb")
}

func TestNovelOpeningStockRejectsRecurringConstructionButAllowsWord(t *testing.T) {
	openings := []string{
		"Lena pulled the heavy nylon webbing through the D-ring on the safety rail.",
		"Lena gripped the heavy framing hammer, her knuckles white against the rubbered handle.",
		"Priya slammed the heavy binder onto the table, the impact echoing through the small office.",
	}
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	message := novelMessageWithOpenings(novelStagingMessage(1950, 2450, ending), openings)
	r := novelTestRun(message)
	contract := r.novelContract()
	w, ok := r.lengthTarget()
	require.True(t, ok)
	plan := buildNovelStagePlan(&r, w, contract)
	require.Len(t, plan.beats, 5)
	rules := novelStageRules(&r, writingPrompt{role: "write.default"}, contract, plan, plan.beats[0], len(plan.beats), 0, 370, 510, nil, "")
	require.Contains(t, rules, "Lena pulled the heavy nylon webbing")
	require.Contains(t, rules, "Detected recurring opening constructions")
	nonOpeningRules := novelStageRules(&r, writingPrompt{role: "write.default"}, contract, plan, plan.beats[1], len(plan.beats), 400, 430, 510, nil, "")
	require.NotContains(t, nonOpeningRules, "Cross-chapter opening memory")

	require.Contains(t, novelOpeningStockProblem("Lena gripped the putty knife and tapped the blistered steel.", plan),
		`repeated opening phrase "lena gripped the"`)
	// A single name plus past-tense verb, a common article, or a shared
	// grammatical shape is not repeated language and must not be rejected.
	require.Empty(t, novelOpeningStockProblem("Verna shoved the heavy folder across the scarred oak table.", plan))
	require.Empty(t, novelOpeningStockProblem("After the rain, the heavy iron rail glistened beside the gantry.", plan))
	require.Empty(t, novelOpeningStockProblem("Beside the gantry, the heavy iron rail glistened after the rain.", plan))
	require.Empty(t, novelOpeningStockProblem("Rain ticked from the gantry and ran along the heavy rail.", plan))
	require.Empty(t, novelOpeningStockProblem("The heavy rain fell.", plan))
	require.Empty(t, novelOpeningStockProblem("Lena waited.", plan))
	require.Empty(t, novelOpeningStockProblem("Lena married Ben in July.", plan))
	require.Empty(t, novelOpeningStockProblem("Nate waited by the door.", plan))

	// The same kind of sentence is allowed on a later beat, not just the opening.
	body := "Lena gripped the putty knife and checked every page before she spoke to the crew about the next measurement at the north truss today. " + novelWords(25, "after")
	require.Empty(t, novelStageBeatProblemForBeat("", body, contract, plan.beats[1], 25, 100, nil, plan))
	require.Contains(t, novelStageBeatProblemForBeat("", body, contract, plan.beats[0], 25, 100, nil, plan),
		`repeated opening phrase "lena gripped the"`)
}

func TestNovelStagedBeatRetriesRecurringOpeningConstruction(t *testing.T) {
	ending := "The paint came away under her thumbnail in a curl the color of an old bruise."
	openings := []string{
		"Lena pulled the heavy nylon webbing through the D-ring on the safety rail.",
		"Lena gripped the heavy framing hammer, her knuckles white against the rubbered handle.",
		"Priya slammed the heavy binder onto the table, the impact echoing through the small office.",
	}
	message := novelMessageWithOpenings(novelStagingMessage(1950, 2450, ending), openings)
	anchors := []string{"Halloway Swing Bridge", "Nate Ibarra"}
	stockBeat := "Lena gripped the heavy putty knife while Halloway Swing Bridge and Nate Ibarra stayed in view. " + novelStagingProse("one", 390, anchors...)
	freshBeat := "From the gantry above Halloway Swing Bridge, rainwater ticked into the gravel while Nate Ibarra waited. " + novelStagingProse("one", 385, anchors...)
	replies := []string{
		stockBeat,
		freshBeat,
		novelStagingProse("two", 430, "N-14"),
		novelStagingProse("three", 430),
		novelStagingProse("four", 430),
		novelStagingProse("five", 390) + "\n\n" + ending,
	}
	service, _ := newTestService(t)
	g := &novelGateway{replies: replies}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: message, LocalOnly: true}, Situation: &Situation{ID: "novel-chapter"}}
	drafts, err := s.completeDrafts(t.Context(), &r, "write.default", "Write the requested prose.", "brief")
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	got := drafts[0]
	require.True(t, strings.HasPrefix(got, "From the gantry above Halloway Swing Bridge"))
	require.NotContains(t, got, "Lena gripped the heavy putty knife")
	require.True(t, strings.HasSuffix(got, ending))
	require.Len(t, g.requests, 6)
	require.Contains(t, g.requests[0].Instruction, "Cross-chapter opening memory")
	require.Contains(t, g.requests[0].Instruction, "Detected recurring opening constructions")
	require.Contains(t, g.requests[1].Instruction, "previous beat attempt was rejected")
	require.Contains(t, g.requests[1].Instruction, "repeated opening phrase")
	require.Equal(t, 1, r.LengthRepair.RejectedInsertReasons[`reopened with the repeated opening phrase "lena gripped the" from earlier chapters; choose a different opening construction`])
}

func TestNovelOpeningStockBlocksOnlyConcreteRepeatedLanguage(t *testing.T) {
	acceptance := novelStagePlan{openings: []string{
		"Lena gripped a hammer.",
		"Nate scratched his head.",
	}}
	for _, line := range []string{
		"Lena waited.",
		"Lena married Ben in July.",
		"Lena gripped the wheel.",
		"Nate waited by the door.",
	} {
		require.Empty(t, novelOpeningStockProblem(line, acceptance), line)
	}

	singleStem := novelStagePlan{openings: []string{"Lena gripped a hammer."}}
	require.Empty(t, novelOpeningStockProblem("Lena gripped the wheel.", singleStem))

	twoStems := novelStagePlan{openings: []string{
		"Lena gripped a hammer.",
		"Lena gripped the rail.",
	}}
	require.Contains(t, novelOpeningStockProblem("Lena gripped her coat.", twoStems),
		`repeated two-word opening stem "lena gripped"`)
	// A different two-word stem with the same name is not the repeated stem.
	require.Empty(t, novelOpeningStockProblem("Lena waited by the rail.", twoStems))

	repeatedPhrase := novelStagePlan{openings: []string{"The heavy oak doors groaned open."}}
	require.Contains(t, novelOpeningStockProblem("The heavy oak doors swung wide.", repeatedPhrase),
		`repeated opening phrase "the heavy oak"`)
	require.Empty(t, novelOpeningStockProblem("The heavy rain fell.", repeatedPhrase))
}
