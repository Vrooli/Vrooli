package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
)

var ServingRoutes = []route{
	{"voice", "GET", "drafts/{piece}/voice", "Read a private voice binding"},
	{"attach", "PUT", "drafts/{piece}/voice", "Attach an exact private voice without changing draft text"},
	{"detach", "DELETE", "drafts/{piece}/voice", "Detach a private voice"},
	{"rollback", "POST", "drafts/{piece}/voice/rollback", "Restore a prior authorized private voice"},
}

type Binding struct {
	Piece    string `json:"pieceId"`
	Job      string `json:"jobId,omitempty"`
	Receipt  string `json:"receipt,omitempty"`
	Previous string `json:"previousJobId,omitempty"`
	Role     string `json:"role,omitempty"`
	Model    string `json:"model,omitempty"`
}

func BoundVoice(ctx context.Context, db voiceDB, piece string) (Binding, error) {
	b := Binding{Piece: piece}
	e := db.QueryRowContext(ctx, "SELECT job,receipt,prior_job FROM training_bindings WHERE piece=?", piece).Scan(&b.Job, &b.Receipt, &b.Previous)
	if errors.Is(e, sql.ErrNoRows) {
		return b, nil
	}
	if e != nil {
		return b, e
	}
	if b.Job != "" {
		v, e := voice(ctx, db, b.Job)
		if e != nil || v.Receipt != b.Receipt {
			return b, errProof
		}
		b.Role = v.Role
		b.Model = v.Model
	}
	return b, nil
}

func bindingComplete(expected Binding) bool {
	return expected.Piece != "" && expected.Job != "" && expected.Receipt != ""
}

func bindingMatches(current, expected Binding) bool {
	if current.Job == "" || current.Receipt != expected.Receipt {
		return false
	}
	return current.Job == expected.Job
}

func expectedVoiceMatches(expected Binding, v PrivateVoice) bool {
	if expected.Role != "" && expected.Role != v.Role {
		return false
	}
	return expected.Model == "" || expected.Model == v.Model
}

func VerifyBinding(ctx context.Context, db *sql.DB, expected Binding) (PrivateVoice, error) {
	if !bindingComplete(expected) {
		return PrivateVoice{}, errProof
	}
	current, e := BoundVoice(ctx, db, expected.Piece)
	if e != nil || !bindingMatches(current, expected) {
		return PrivateVoice{}, errProof
	}
	v, e := voice(ctx, db, current.Job)
	if e != nil {
		return v, e
	}
	if !expectedVoiceMatches(expected, v) {
		return PrivateVoice{}, errProof
	}
	m, e := privateRoute(ctx, current.Job)
	if e != nil || m.Model != v.Model || m.Provider != v.Provider {
		return PrivateVoice{}, errProof
	}
	return v, nil
}

func (s trainingStore) binding(op string, w http.ResponseWriter, r *http.Request) {
	piece := r.PathValue("piece")
	ctx := r.Context()
	var exists int
	if s.db.QueryRowContext(ctx, "SELECT count(*) FROM desk_pieces WHERE owner='local' AND id=?", piece).Scan(&exists) != nil || exists != 1 {
		writeError(w, 404, "Draft unavailable.")
		return
	}
	var in attachment
	target, ok := s.requestedVoice(w, r, op, &in)
	if !ok {
		return
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		writeError(w, 503, "Binding storage unavailable.")
		return
	}
	defer tx.Rollback()
	old, e := boundVoiceForWrite(ctx, tx, piece, op)
	if e != nil {
		writeError(w, 409, e.Error())
		return
	}
	if op == "voice" {
		writeJSON(w, 200, old)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	digest := checksum(encode([]any{op, piece, in}))
	if replayBinding(w, tx, key, digest) {
		return
	}
	target, err := old.resolve(ctx, tx, op, target)
	if err != nil {
		writeError(w, 409, err.Error())
		return
	}
	old.bind(ctx, w, tx, target, key, digest)
}

type attachment struct {
	Job     string `json:"jobId"`
	Receipt string
}

func boundVoiceForWrite(ctx context.Context, tx *sql.Tx, piece, op string) (Binding, error) {
	old, e := BoundVoice(ctx, tx, piece)
	if e == nil {
		return old, nil
	}
	if op == "detach" && errors.Is(e, errProof) {
		return Binding{Piece: piece, Job: old.Job, Receipt: old.Receipt}, nil
	}
	if errors.Is(e, errProof) {
		return old, errProof
	}
	return old, errors.New("Binding storage unavailable.")
}

func (s trainingStore) requestedVoice(w http.ResponseWriter, r *http.Request, op string, in *attachment) (PrivateVoice, bool) {
	if op == "attach" && !decodeBody(w, r, in) {
		return PrivateVoice{}, false
	}
	var target PrivateVoice
	var e error
	if op == "attach" {
		target, e = voice(r.Context(), s.db, in.Job)
		if e != nil || target.Receipt != in.Receipt {
			writeError(w, 409, errProof.Error())
			return PrivateVoice{}, false
		}
	}
	return target, true
}

func replayBinding(w http.ResponseWriter, tx *sql.Tx, key, digest string) bool {
	if key == "" || len(key) > 160 {
		writeError(w, 400, "send an Idempotency-Key")
		return true
	}
	var priorHash, response string
	if tx.QueryRow("SELECT digest,payload FROM training_binding_events WHERE key=?", key).Scan(&priorHash, &response) == nil {
		if priorHash != digest {
			writeError(w, 409, "Binding key already used.")
			return true
		}
		writeJSON(w, 200, json.RawMessage(response))
		return true
	}
	return false
}

func (old Binding) resolve(ctx context.Context, tx *sql.Tx, op string, target PrivateVoice) (PrivateVoice, error) {
	if op == "rollback" {
		if old.Previous == "" {
			return PrivateVoice{}, errors.New("No previous voice to restore.")
		}
		var e error
		target, e = voice(ctx, tx, old.Previous)
		var prior string
		if e != nil || tx.QueryRow("SELECT prior_receipt FROM training_bindings WHERE piece=?", old.Piece).Scan(&prior) != nil || target.Receipt != prior {
			return PrivateVoice{}, errors.New("The previous voice is no longer authorized or intact. Attach a current verified voice.")
		}
	}
	if target.Job != "" {
		m, err := privateRoute(ctx, target.Job)
		if err != nil || m.Model != target.Model || m.Provider != target.Provider {
			return PrivateVoice{}, errProof
		}
	}
	return target, nil
}

func restorablePrior(ctx context.Context, tx *sql.Tx, old Binding) (string, string) {
	if old.Job == "" || old.Receipt == "" {
		return "", ""
	}
	if _, e := voice(ctx, tx, old.Job); e != nil || old.Receipt == "" {
		return "", ""
	}
	return old.Job, old.Receipt
}

func (old Binding) bind(ctx context.Context, w http.ResponseWriter, tx *sql.Tx, target PrivateVoice, key, digest string) {
	piece := old.Piece
	if old.Job != target.Job || old.Receipt != target.Receipt {
		priorJob, priorReceipt := restorablePrior(ctx, tx, old)
		_, e := tx.Exec("INSERT INTO training_bindings VALUES(?,?,?,?,?) ON CONFLICT(piece) DO UPDATE SET job=excluded.job,receipt=excluded.receipt,prior_job=excluded.prior_job,prior_receipt=excluded.prior_receipt", piece, target.Job, target.Receipt, priorJob, priorReceipt)
		if e != nil {
			writeError(w, 409, "The binding changed. Refresh the draft.")
			return
		}
	}
	b, e := BoundVoice(ctx, tx, piece)
	if e != nil {
		writeError(w, 409, errProof.Error())
		return
	}
	if _, e = tx.Exec("INSERT INTO training_binding_events VALUES(?,?,?,?)", key, digest, encode(b), now()); e != nil || tx.Commit() != nil {
		writeError(w, 409, "Refresh your draft and retry.")
		return
	}
	writeJSON(w, 200, b)
}
