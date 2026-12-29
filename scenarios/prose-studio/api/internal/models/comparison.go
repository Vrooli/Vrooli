package models

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type vote struct {
	CaseID, Vote string
	Facts        bool
	Notes        string
}

type reading struct {
	ID       string `json:"id"`
	A        string `json:"a"`
	B        string `json:"b"`
	Original string `json:"original"`
	Goal     string `json:"goal"`
	Vote     string `json:"vote,omitempty"`
}

func (s trainingStore) comparison(op string, job jobRecord, plan string, w http.ResponseWriter, r *http.Request) {
	result, original, e := loadComparison(plan, job)
	if e != nil {
		writeError(w, 409, e.Error())
		return
	}
	if !s.currentSuite(r.Context(), plan, result) {
		writeError(w, 409, "The comparison suite changed. Evaluate the frozen suite again.")
		return
	}
	digest := checksum(string(job.Result.Evaluation))
	decision, ok := result.requestVote(w, r, op, digest)
	if !ok {
		return
	}
	f, ok := stageEvaluation(w, plan, job)
	if !ok {
		return
	}
	defer os.Remove(f.Name())
	eligible := s.gate(r.Context(), plan, f.Name(), job.State, result)
	review := reviewBatch{job: job.ID, digest: digest, eligible: eligible, original: original}
	if !review.record(w, r.Context(), s.db, result, decision) {
		return
	}
	eligible = review.eligible
	reason := "All required readings and automatic checks must pass. Your current voice stays in place."
	if eligible {
		reason = "A verified local serving canary is required before attaching this voice."
	}
	if op == "promote" {
		if !review.confirm(w, r, reason) {
			return
		}
		inputs := make(map[string]string, len(original))
		for id, source := range original {
			inputs[id] = source.Input
		}
		v, e := s.promote(r.Context(), job, result, inputs, review.manifest, f.Name())
		if e != nil {
			writeError(w, 409, e.Error())
			return
		}
		writeJSON(w, 200, v)
		return
	}
	body := object{"cases": review.readings, "eligible": eligible, "reason": reason}
	if op == "comparison" {
		if diagnostics, ok := result.diagnostics(); ok {
			body["diagnostics"] = diagnostics
		}
	}
	writeJSON(w, 200, body)
}

func (result evaluation) bindVote(w http.ResponseWriter, decision *vote, digest string) bool {
	found := false
	identical := false
	for _, c := range result.Cases {
		if checksum(digest+c.ID) == decision.CaseID {
			decision.CaseID = c.ID
			found = true
			identical = c.identicalReadings()
			break
		}
	}
	if !found || len(decision.Notes) > 4000 {
		writeError(w, 422, "choose a current reading and provide short notes")
		return false
	}
	switch decision.Vote {
	case "a", "b":
		if identical {
			writeError(w, 422, "These readings are identical. Choose tie or reject both.")
			return false
		}
	case "tie", "reject":
	default:
		writeError(w, 422, "choose a reading, tie or reject both")
		return false
	}
	return true
}

func (c comparisonCase) identicalReadings() bool {
	return strings.TrimSpace(c.Base) == strings.TrimSpace(c.Candidate)
}

func (c comparisonCase) lockReading(tx *sql.Tx, job, digest string, original comparisonSource, decision vote) (reading, bool, error) {
	var swap bool
	var locked string
	var random [1]byte
	rand.Read(random[:])
	if _, e := tx.Exec("INSERT OR IGNORE INTO training_readings VALUES(?,?,?,?, '')", job, digest, c.ID, random[0]%2); e != nil {
		return reading{}, false, errors.New("Reload this reading.")
	}
	if tx.QueryRow("SELECT swap,vote FROM training_readings WHERE job=? AND digest=? AND case_id=?", job, digest, c.ID).Scan(&swap, &locked) != nil {
		return reading{}, false, errors.New("Reading unavailable.")
	}
	if decision.CaseID == c.ID {
		if locked != "" && locked != encode(decision) {
			return reading{}, false, errors.New("This vote is already locked.")
		}
		locked = encode(decision)
		if _, e := tx.Exec("UPDATE training_readings SET vote=? WHERE job=? AND digest=? AND case_id=?", locked, job, digest, c.ID); e != nil {
			return reading{}, false, errors.New("Could not lock this vote.")
		}
	}
	return c.blindReading(digest, original, locked, swap)
}

func (c comparisonCase) blindReading(digest string, original comparisonSource, locked string, swap bool) (reading, bool, error) {
	a, b, candidate := c.Base, c.Candidate, "b"
	if swap {
		a, b, candidate = b, a, "a"
	}
	eligible := true
	var v vote
	if json.Unmarshal([]byte(locked), &v) != nil || v.Vote != candidate || !v.Facts || !candidateFacts(original, c.Candidate) || (c.identicalReadings() && (v.Vote == "a" || v.Vote == "b")) {
		eligible = false
	}
	return reading{checksum(digest + c.ID), a, b, original.Input, "Preserve every fact and write naturally.", v.Vote}, eligible, nil
}

func (review *reviewBatch) record(w http.ResponseWriter, ctx context.Context, db *sql.DB, result evaluation, decision vote) bool {
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		writeError(w, 503, "Private storage unavailable.")
		return false
	}
	defer tx.Rollback()
	var manifest string
	if tx.QueryRow("SELECT j.manifest FROM training_jobs j JOIN training_snapshots s ON j.manifest=s.manifest WHERE j.id=? AND s.revoked=0", review.job).Scan(&manifest) != nil {
		writeError(w, 409, "No active permission for this evaluation.")
		return false
	}
	if copied(filepath.Join(filepath.Dir(manifest), "train.jsonl"), result.Cases) {
		review.eligible = false
	}

	readings := []reading{}
	for _, c := range result.Cases {
		reading, ok, err := c.lockReading(tx, review.job, review.digest, review.original[c.ID], decision)
		if err != nil {
			writeError(w, 409, err.Error())
			return false
		}
		review.eligible = review.eligible && ok
		readings = append(readings, reading)
	}
	if tx.Commit() != nil {
		writeError(w, 409, "Refresh the comparison.")
		return false
	}
	review.manifest = manifest
	review.readings = readings
	return true
}

type reviewBatch struct {
	job, digest, manifest string
	eligible              bool
	original              map[string]comparisonSource
	readings              []reading
}

func (review reviewBatch) confirm(w http.ResponseWriter, r *http.Request, reason string) bool {
	if !review.eligible {
		writeError(w, 409, reason)
		return false
	}
	var in struct{ Confirmation string }
	if !decodeBody(w, r, &in) {
		return false
	}
	if in.Confirmation != "I reviewed this voice and authorize private use" {
		writeError(w, 409, "Confirm private use of this voice after reviewing all comparisons.")
		return false
	}
	return true
}

func (result evaluation) requestVote(w http.ResponseWriter, r *http.Request, op, digest string) (vote, bool) {
	var decision vote
	if op == "votes" {
		if !decodeBody(w, r, &decision) {
			return vote{}, false
		}
		if !result.bindVote(w, &decision, digest) {
			return vote{}, false
		}
	}
	return decision, true
}
