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

func assignment(p *store.Production, format string, cuts []store.Version, posture string) []string {
	lines := []string{"Work in the Vrooli checkout on the Video Studio host. Direct, render and register a finished film for human review in Works. Preserve earlier cuts. Leave approval and publication to the operator.", "", "Assignment"}
	if len(cuts) > 0 {
		lines[0] = "Watch the existing cut before changing it. Inspect the exact version, source manifest and outstanding feedback in Works. Preserve what works. Revise only where a stronger result is demonstrable. Keep the prior bytes and leave approval and publication to the operator."
	}
	if format == "" {
		lines = append(lines, "Run video-studio formats list --json and set FORMAT to the compatible format key you choose.")
	} else {
		lines = append(lines, "FORMAT="+shellArg(format))
	}
	if p == nil {
		lines = append(lines, "Use the accompanying commission. If the subject is missing, establish it before rendering. For a new film run video-studio productions create --title \"$TITLE\" --format \"$FORMAT\" --json with the chosen title and format. Use the returned production ID as WORK.")
	} else {
		lines = append(lines, p.Title, p.Summary, "video-studio productions show "+shellArg(p.ID)+" --json")
		if len(cuts) == 0 {
			lines = append(lines, "WORK="+shellArg(p.ID), "Current stage: "+p.Stage+". Check saved artifacts before repeating work.")
		} else {
			work := cuts[0].WorkID
			for _, v := range cuts {
				if v.WorkID != work {
					work = ""
					break
				}
			}
			if work != "" {
				lines = append(lines, "WORK="+shellArg(work), "video-studio show \"$WORK\" --json")
			} else {
				lines = append(lines, "Set WORK to the original work of the version you choose.")
			}
		}
		brief := copyMap(p.Brief)
		plan := copyMap(p.Plan)
		// Full alternative treatments stay available via productions show.
		delete(plan, "directions")
		for k, v := range map[string]string{"title": p.Title, "summary": p.Summary, "campaign": p.Campaign, "product": p.Product, "category": p.Category, "lane": p.Lane, "ad_format": p.AdFormat, "hook_archetype": p.ChosenHook(), "objective": p.Objective, "audience": p.Audience, "offer": p.Offer, "success_metric": p.SuccessMetric} {
			if v != "" {
				brief[k] = v
			}
		}
		delete(brief, "title")
		delete(brief, "summary")
		guidance := copyMap(p.Guidance)
		for _, key := range []string{"posture", "research", "skills", "ambition", "deviations", "recorded"} {
			delete(guidance, key)
		}
		if guidance["note"] == defaultGuidanceNote {
			delete(guidance, "note")
		}
		// Keep written direction. Exact references appear with their feedback below.
		if refs, ok := guidance["references"].([]any); ok {
			var other []any
			for _, ref := range refs {
				obj := mapFrom(ref)
				if strings.TrimSpace(stringFrom(obj["version_id"])) == "" || len(obj) > 2 {
					other = append(other, ref)
				}
			}
			if len(other) > 0 {
				guidance["references"] = other
			} else {
				delete(guidance, "references")
			}
		}
		for _, part := range []struct {
			label string
			data  map[string]any
		}{{"Brief", brief}, {"Saved plan", plan}, {"Additional direction", guidance}} {
			if len(part.data) > 0 {
				raw, _ := json.MarshalIndent(part.data, "", "  ")
				lines = append(lines, part.label, string(raw))
			}
		}
		if format == p.FormatKey {
			keys := []string{"channel", "aspect_ratio", "runtime_seconds", "pins", "primary_aesthetic", "secondary_aesthetic", "story_device", "text_kit", "palette_system", "type_treatment", "motion_language", "sound_palette", "structure", "quality_rules"}
			if p.AutomaticStyle() {
				lines = append(lines, fmt.Sprintf("Honor named choices and pins. The automatic style card (seed %v) is optional inspiration in productions show. Invent the treatment from the subject.", p.StyleCard["draw_seed"]))
				keys = []string{"pins"}
				if posture != "open" {
					keys = append(keys, "quality_rules")
				}
			}
			for _, key := range keys {
				if value, ok := p.StyleCard[key]; ok && value != nil && value != "" {
					if key == "pins" && len(mapFrom(value)) == 0 {
						continue
					}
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
	if len(r.Examples) == 0 {
		return nil
	}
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

const direction = `
Make the cut
Let the intended viewer response guide the form. If you could swap in an unrelated subject, rebuild the idea around a detail unique to this one. Test the hardest moment in motion before committing to the full edit.
Watch the exported file at normal speed and at destination size. Check the first frame, the fastest caption, audio sync, intelligibility and the final hold. Replay muted for visual clarity. Fix weak beats and recheck the changed time ranges. Record measured failures separately from creative judgments.

Register for review
`

const newWork = `Use the production ID as the work ID for a new film. Check for an existing work first. For revisions keep the original work ID and add a fresh version.
video-studio show "$WORK" --json
Only if the work is absent, set TITLE from the brief and run
video-studio create-work --purpose concept --id "$WORK" --title "$TITLE" --format "$FORMAT" --json
`

const delivery = `Set FILE and MANIFEST to absolute paths on the host, OWNER to the producer, RIGHTS to the actual usage terms and MODELS to a JSON task-to-model map. Use measured stream values and omit audio flags for silent films.
ffprobe -v error -show_streams -show_format -of json "$FILE"
video-studio create-version "$WORK" --status review --uri "file://$FILE" --owner "$OWNER" --manifest "$MANIFEST" --rights "$RIGHTS" --models "$MODELS" --duration "$SECONDS_LONG" --width "$WIDTH" --height "$HEIGHT" --fps "$FPS" --video-codec "$VIDEO_CODEC" --audio-codec "$AUDIO_CODEC" --json
Set CUT to the returned version ID.
video-studio quality sync --version-id "$CUT"
video-studio quality snapshot "$CUT" --json
Confirm playback in Works and verify the production link. Return work and version IDs, master and source paths, runtime, timecoded evidence of the payoff and any remaining gaps. If blocked, identify the failed step and preserve the usable artifacts.`
