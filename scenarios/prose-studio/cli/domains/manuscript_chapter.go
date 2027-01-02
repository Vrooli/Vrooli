package domains

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type manuscriptRequest struct {
	ID, PieceID, Status, RunID, ResultID, BaseID, Token, Error string
	Generation                                                 int
	EditedCandidate                                            *string
	Candidates                                                 []string
}

func (s *manuscriptSession) chapter(index int, base chapterState) (chapterRef, bool, error) {
	q, err := s.proposal(index, base)
	if err != nil {
		return chapterRef{}, false, err
	}
	if len(q.Candidates) != 1 {
		return chapterRef{}, false, s.paused(q, "missing draft")
	}
	body, err := s.reviewProposal(index, q)
	if err != nil {
		return chapterRef{}, false, s.paused(q, err.Error())
	}
	fresh := q.Status == "available"
	if fresh {
		q, err = s.accept(base, q, body)
	} else {
		// A desk edit using a different operation key must remain independent.
		q, err = s.apply(base, q, body, q.Token)
	}
	if err != nil {
		return chapterRef{}, false, err
	}
	ref, err := s.checkpoint(index, base, q, body)
	return ref, fresh, err
}

// Replaying the original request key resolves a lost acknowledgement, even
// when applying its proposal already advanced the working generation.
func (s *manuscriptSession) proposal(index int, base chapterState) (manuscriptRequest, error) {
	for attempt := 1; ; attempt++ {
		q, err := s.request(index, base, attempt)
		if err != nil {
			return q, err
		}
		if q.Status == "applied" {
			return q, nil
		}
		if s.shouldDiscardProposal(q) {
			if err = s.discardProposal(base, q); err != nil {
				return q, err
			}
			continue
		}
		return s.pendingProposal(q)
	}
}

func (s *manuscriptSession) shouldDiscardProposal(q manuscriptRequest) bool {
	return q.Status == "discarded" || s.retry == q.ID
}

func (s *manuscriptSession) discardProposal(base chapterState, q manuscriptRequest) error {
	if err := s.discard(base, q); err != nil {
		return err
	}
	if q.ID == s.retry {
		s.retry = ""
	}
	return nil
}

func (s *manuscriptSession) pendingProposal(q manuscriptRequest) (manuscriptRequest, error) {
	if q.Status != "available" {
		return q, s.paused(q, requestPauseReason(q))
	}
	if s.retry != "" {
		return q, errors.New("retry ID does not match the pending chapter")
	}
	return q, nil
}

func requestPauseReason(q manuscriptRequest) string {
	why := q.Status
	if message := strings.TrimSpace(q.Error); message != "" {
		why += ": " + message
	}
	return why
}

func (s *manuscriptSession) request(index int, base chapterState, attempt int) (manuscriptRequest, error) {
	var q manuscriptRequest
	data := map[string]any{"newBrief": true, "count": 1, "message": s.book.instructionWithOpenings(index, s.previous, s.openings, attempt > 1)}
	key := fmt.Sprintf("chapter:%d:%d", index+1, attempt)
	err := s.call("pieces/"+base.ID+"/requests", data, key, base.Generation, &q)
	if err != nil {
		return q, err
	}
	if !validDeskID(q.ID) || q.PieceID != base.ID || q.RunID == "" {
		return q, errors.New("invalid writing receipt")
	}
	err = s.events.Encode(map[string]any{"event": "request", "part": index + 1, "requestId": q.ID, "runId": q.RunID, "attempt": attempt})
	if err != nil {
		return q, err
	}
	return s.await(q)
}

func (s *manuscriptSession) await(q manuscriptRequest) (manuscriptRequest, error) {
	deadline := time.Now().Add(s.timeout)
	for q.Status == "queued" || q.Status == "running" || q.Status == "pending" {
		if time.Until(deadline) < time.Second {
			return q, errors.New("wait expired; request continues on the desk. Resume with the same key")
		}
		time.Sleep(time.Second)
		var next manuscriptRequest
		if err := s.call("requests/"+q.ID, nil, "", 0, &next); err != nil {
			return q, err
		}
		if q.ID != next.ID || q.PieceID != next.PieceID {
			return q, manuscriptConflict
		}
		q = next
	}
	return q, nil
}

func (s *manuscriptSession) paused(q manuscriptRequest, why string) error {
	event := map[string]any{"event": "paused", "requestId": q.ID, "reason": why}
	runID := strings.TrimSpace(q.RunID)
	recovery := ""
	if validDeskID(runID) {
		event["runId"] = runID
		if q.Status == "failed" {
			recovery = manuscriptRecoveryCommand(runID)
			event["recoveryCommand"] = recovery
		}
	}
	if err := s.events.Encode(event); err != nil {
		return err
	}
	message := fmt.Sprintf("%s; review request %s before retrying", why, q.ID)
	if runID != "" && validDeskID(runID) {
		message += "; run " + runID
		if recovery != "" {
			message += "; recover accepted partial prose with " + recovery
		}
	}
	return errors.New(message)
}

// A discard by another writer cannot silently authorize a new generation.
// Only this command's matching discard receipt may advance the attempt.
func (s *manuscriptSession) discard(base chapterState, q manuscriptRequest) error {
	if q.EditedCandidate != nil || q.Token != "" {
		return manuscriptConflict
	}
	var ack manuscriptRequest
	body := map[string]string{"action": "discard"}
	err := s.call("requests/"+q.ID+"/decisions", body, "discard:"+q.ID, base.Generation, &ack)
	if err != nil {
		return err
	}
	if ack.ID != q.ID || ack.Status != "discarded" {
		return manuscriptConflict
	}
	return nil
}

func (s *manuscriptSession) accept(base chapterState, q manuscriptRequest, body string) (manuscriptRequest, error) {
	if q.Token != "" || q.EditedCandidate != nil {
		return q, manuscriptConflict
	}
	var diff struct {
		Preview, Token string
		Stale          bool
	}
	input := map[string]any{"requestId": q.ID, "candidate": body, "version": 1}
	if err := s.call("pieces/"+base.ID+"/compare", input, "", base.Generation, &diff); err != nil {
		return q, err
	}
	if diff.Stale || diff.Token == "" || diff.Preview != body {
		return q, manuscriptConflict
	}
	return s.apply(base, q, body, diff.Token)
}

func (s *manuscriptSession) apply(base chapterState, q manuscriptRequest, body, token string) (manuscriptRequest, error) {
	input := map[string]any{"requestId": q.ID, "candidate": body, "version": 1, "action": "apply", "token": token}
	var ack manuscriptRequest
	err := s.call("requests/"+q.ID+"/decisions", input, "accept:"+q.ID, base.Generation, &ack)
	return ack, err
}

func (s *manuscriptSession) checkpoint(index int, base chapterState, q manuscriptRequest, body string) (chapterRef, error) {
	var current chapterState
	if err := s.call("pieces/"+base.ID, nil, "", 0, &current); err != nil {
		return chapterRef{}, err
	}
	if q.Status != "applied" || q.PieceID != current.ID || q.ResultID != current.HeadID || q.Generation != current.Generation || current.Text != body || current.Cut {
		return chapterRef{}, manuscriptConflict
	}
	s.previous = previousEnding(body)
	s.rememberOpening(body)
	err := s.events.Encode(map[string]any{"event": "accepted", "part": index + 1, "pieceId": current.ID, "revisionId": current.HeadID, "generation": current.Generation})
	return current.chapterRef, err
}

func (s *manuscriptSession) reviewProposal(index int, q manuscriptRequest) (string, error) {
	if q.ID == s.retry && q.Status == "applied" {
		return "", errors.New("request is already applied; resume without --retry")
	}
	if s.repair == q.ID {
		s.repair = ""
		return s.book.reviewBody(index, s.body, s.seen)
	}
	if q.Status == "applied" {
		if q.EditedCandidate == nil {
			return "", manuscriptConflict
		}
		body := *q.EditedCandidate
		if index == len(s.book.Chapters)-1 && s.book.Situation != "novel-chapter" {
			body = strings.TrimSuffix(body, s.book.publicReferences())
		}
		return s.book.reviewBody(index, body, s.seen)
	}
	if s.repair != "" {
		return "", errors.New("repair ID does not match the current proposal")
	}
	return s.book.checkedBody(index, q.Candidates[0], s.seen)
}
