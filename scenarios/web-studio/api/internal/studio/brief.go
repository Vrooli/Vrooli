package studio

import "net/http"

func (s *Studio) handleBrief(w http.ResponseWriter, r *http.Request) {
	work, err := s.GetWork(r.Context(), r.PathValue("id"))
	if err != nil {
		mapErr(w, err)
		return
	}
	label := r.URL.Query().Get("label")
	if label == "" {
		label = work.PrimaryLabel
	}
	for _, v := range work.Versions {
		if label != "" && v.Label != label {
			continue
		}
		open := []Finding{}
		for _, f := range v.Findings {
			if f.State == "open" {
				open = append(open, f)
			}
		}
		var feedback *Feedback
		if v.Feedback.Recorded || len(v.Feedback.Entries) > 0 {
			feedback = &v.Feedback
			// The composer consumes this response directly. Leave binaries in
			// the review and exclude provisional scores and default verdicts.
			if !feedback.Recorded {
				feedback.Verdict = ""
			}
			feedback.Scores = legacyRatings(feedback.Scores)
			feedback.Attachments = nil
			feedback.Markups = nil
			for i, entry := range feedback.Entries {
				feedback.Entries[i].Attachments = nil
				feedback.Entries[i].Markups = nil
				for k, rating := range entry.Ratings {
					if feedback.Scores == nil {
						feedback.Scores = map[string]int{}
					}
					feedback.Scores[k] = rating
				}
			}
		}
		all, order, err := s.listDecisions(r.Context())
		if err != nil {
			mapErr(w, err)
			return
		}
		decisions := []Decision{}
		for _, id := range order {
			d := all[id]
			if d.WorkID == work.ID && (d.VersionLabel == v.Label || d.CompareLabel == v.Label) {
				decisions = append(decisions, d)
			}
		}
		rows, err := s.qualityFindings(r.Context())
		if err != nil {
			mapErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"recurringAcrossWorks": recurring(rows, work.ID), "workId": work.ID, "label": v.Label, "sourceHash": v.SourceHash, "openFindings": open, "feedback": feedback, "decisions": decisions, "revises": v.Revises, "notes": v.Notes, "checks": v.Checks})
		return
	}
	mapErr(w, ErrNotFound)
}
