package prose

// deskCandidateChecks binds each candidate to the same read-only advisory
// checks the desk shows for exact saved text. It never edits the piece.
func deskCandidateChecks(p DeskPiece, candidates []string) []CandidateAuthorChecks {
	if len(candidates) == 0 {
		return nil
	}
	out := make([]CandidateAuthorChecks, 0, len(candidates))
	for _, candidate := range candidates {
		view := p
		view.Text = candidate
		checks := currentDeskAuthorChecks(view)
		if checks == nil {
			checks = []AuthorCheck{}
		}
		out = append(out, CandidateAuthorChecks{Text: candidate, Checks: checks})
	}
	return out
}
