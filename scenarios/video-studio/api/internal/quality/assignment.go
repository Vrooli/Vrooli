package quality

import (
	"encoding/json"
	"fmt"
	"strings"
	"video-studio/internal/store"
)

func shellArg(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func assignment(p *store.Production, format string) []string {
	lines := []string{"Work in the Vrooli checkout on the Video Studio host. Direct, render and register a finished film for human review in Works. Preserve earlier cuts. Leave approval and publication to the operator.", "", "Assignment"}
	if format == "" {
		lines = append(lines, "Run video-studio formats list --json and set FORMAT to the compatible format key you choose.")
	} else {
		lines = append(lines, "FORMAT="+shellArg(format))
	}
	if p == nil {
		lines = append(lines, "Use the accompanying commission. If the subject is missing, establish it before rendering. For a new film run video-studio productions create --title \"$TITLE\" --format \"$FORMAT\" --json with the chosen title and format. Use the returned production ID as WORK.")
	} else {
		lines = append(lines, p.Title, p.Summary, "WORK="+shellArg(p.ID), "video-studio productions show \"$WORK\" --json", "Current stage: "+p.Stage+". Check saved artifacts before repeating work.")
		brief := copyMap(p.Brief)
		for k, v := range map[string]string{"title": p.Title, "summary": p.Summary, "campaign": p.Campaign, "product": p.Product, "category": p.Category, "lane": p.Lane, "ad_format": p.AdFormat, "hook_archetype": p.HookArchetype, "objective": p.Objective, "audience": p.Audience, "offer": p.Offer, "success_metric": p.SuccessMetric} {
			if v != "" {
				brief[k] = v
			}
		}
		delete(brief, "title")
		delete(brief, "summary")
		guidance := copyMap(p.Guidance)
		for _, key := range []string{"posture", "research", "skills", "ambition", "deviations"} {
			delete(guidance, key)
		}
		for _, part := range []struct {
			label string
			data  map[string]any
		}{{"Brief", brief}, {"Saved plan", p.Plan}, {"Additional direction", guidance}} {
			if len(part.data) > 0 {
				raw, _ := json.MarshalIndent(part.data, "", "  ")
				lines = append(lines, part.label, string(raw))
			}
		}
		if format == p.FormatKey {
			for _, key := range []string{"channel", "aspect_ratio", "runtime_seconds", "pins", "primary_aesthetic", "secondary_aesthetic", "story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette", "structure", "quality_rules"} {
				if value, ok := p.StyleCard[key]; ok && value != nil && value != "" {
					raw, _ := json.Marshal(value)
					lines = append(lines, key+" = "+string(raw))
				}
			}
		} else {
			lines = append(lines, "This format overrides the saved format. Recheck the style card against the new destination.")
		}
	}
	lines = append(lines, "video-studio formats show \"$FORMAT\" --json")
	return append(lines, "", "Direction")
}

func formatEvidence(r *ShowcaseRoute) []string {
	lines := []string{"", fmt.Sprintf("Library evidence for %s (%s). %d/%d rated, %d approved, %d open high findings.", r.Name, r.State, r.Rated, len(r.Examples), r.Approved, r.Blockers), "Treat comments as evidence about those exact cuts. Transfer a choice only when it serves this audience."}
	for i, ex := range r.Examples {
		if i >= 4 {
			break
		}
		verdict := "unrated"
		if v := ex.Review; v != nil && v.Rating != nil {
			verdict = fmt.Sprintf("%g/%g %s by %s. Feedback %.400q", *v.Rating, v.Scale, v.Decision, v.Reviewer, v.Feedback)
		}
		lines = append(lines, fmt.Sprintf("video-studio show %s --json", shellArg(ex.WorkID)), fmt.Sprintf("Version %s · %s", ex.VersionID, verdict))
	}
	return lines
}

const delivery = `
Make the cut
State what should change for the viewer by the last frame. Tie the opening image to a specific promise and show the moment that earns it. Map each beat to seconds, visible action, words and sound. Test the riskiest transition or performance in a short render before committing to the full edit.
Watch the exported file at normal speed and at destination size. Check the first frame, the fastest caption, audio sync, intelligibility and the final hold. Replay muted for visual clarity. Fix weak beats and recheck the changed time ranges. Record measured failures separately from creative judgments.

Register for review
Use the production ID as the work ID for a new film. Check for an existing work first. For revisions keep the original work ID and add a fresh version.
video-studio show "$WORK" --json
Only if the work is absent, set TITLE from the brief and run
video-studio create-work --purpose concept --id "$WORK" --title "$TITLE" --format "$FORMAT" --json
Set FILE and MANIFEST to absolute paths on the host, OWNER to the producer, RIGHTS to the actual usage terms and MODELS to a JSON task-to-model map. Use measured stream values and omit audio flags for silent films.
ffprobe -v error -show_streams -show_format -of json "$FILE"
video-studio create-version "$WORK" --status review --uri "file://$FILE" --owner "$OWNER" --manifest "$MANIFEST" --rights "$RIGHTS" --models "$MODELS" --duration "$SECONDS_LONG" --width "$WIDTH" --height "$HEIGHT" --fps "$FPS" --video-codec "$VIDEO_CODEC" --audio-codec "$AUDIO_CODEC" --json
Set CUT to the returned version ID.
video-studio quality sync --version-id "$CUT"
video-studio quality snapshot "$CUT" --json
Confirm playback in Works and verify the production link. Return work and version IDs, master and source paths, runtime, timecoded evidence of the payoff and any remaining gaps. If blocked, identify the failed step and preserve the usable artifacts.`
