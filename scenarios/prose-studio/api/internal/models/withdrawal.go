package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// Withdrawal provenance is append-only so an operator can reconstruct who
// asked, which lineage was provably affected and whether a stop was confirmed.
const withdrawalAuditSchema = `CREATE TABLE IF NOT EXISTS training_withdrawal_audit(
 id TEXT PRIMARY KEY,
 corpus TEXT NOT NULL,
 sample TEXT NOT NULL,
 kind TEXT NOT NULL,
 created TEXT NOT NULL,
 payload TEXT NOT NULL
)`

type withdrawalSnapshot struct {
	Manifest       string `json:"manifest"`
	Proof          string `json:"proof"`
	AlreadyRevoked bool   `json:"alreadyRevoked"`
}

type withdrawalJob struct {
	ID, Plan, Submitted, Receipt, Manifest string
}

type withdrawalCleanup struct {
	WithdrawalID   string   `json:"withdrawalId,omitempty"`
	CorpusID       string   `json:"corpusId,omitempty"`
	SampleID       string   `json:"sampleId,omitempty"`
	JobID          string   `json:"jobId"`
	State          string   `json:"state"`
	Reason         string   `json:"reason,omitempty"`
	ForgeState     string   `json:"forgeState,omitempty"`
	QueueState     string   `json:"queueState,omitempty"`
	VerifiedAt     string   `json:"verifiedAt,omitempty"`
	ObservedAt     string   `json:"observedAt,omitempty"`
	ArtifactDigest []string `json:"artifactDigests,omitempty"`
}

// withdrawSampleLineage runs inside the existing catalog transaction. Only
// snapshots whose receipt proves the sample identity, or whose lineage cannot
// be read at all, are revoked. External stop attempts are verified against the
// Forge ledger and capacity queue; unconfirmed stops stay unresolved.
func (s trainingStore) withdrawSampleLineage(ctx context.Context, tx *sql.Tx, c *Corpus, a *Sample, r *http.Request) error {
	if err := ensureWithdrawalSchema(tx); err != nil {
		return err
	}
	snaps, err := affectedSnapshots(tx, c.ID, a.ID)
	if err != nil {
		return err
	}
	issues, err := revokeAffectedSnapshots(tx, snaps)
	if err != nil {
		return err
	}
	jobs, err := jobsForSnapshots(tx, snaps)
	if err != nil {
		return err
	}
	jobIDs := make([]string, 0, len(jobs))
	for _, j := range jobs {
		jobIDs = append(jobIDs, j.ID)
	}
	bindings, replayKeys, err := detachAffectedLineage(tx, jobIDs)
	if err != nil {
		return err
	}
	cleanups := s.cleanupWithdrawalJobs(ctx, jobs)
	previews, actionKeys, err := invalidateWithdrawalReplays(tx, c.ID, jobIDs)
	if err != nil {
		return err
	}
	event := withdrawalEvent(c, a, snaps, jobs, cleanups, bindings, previews, replayKeys+actionKeys, issues)
	if err = insertWithdrawalAudit(tx, uuid.NewString(), c.ID, a.ID, "withdrawn", event); err != nil {
		return err
	}
	if err = insertCleanupAudits(tx, c.ID, a.ID, cleanups); err != nil {
		return err
	}
	markWithdrawalRequest(r)
	return nil
}

func ensureWithdrawalSchema(tx *sql.Tx) error {
	if _, err := tx.Exec(withdrawalAuditSchema); err != nil {
		return err
	}
	_, err := tx.Exec("CREATE INDEX IF NOT EXISTS training_withdrawal_kind ON training_withdrawal_audit(kind,created)")
	return err
}

func affectedSnapshots(tx *sql.Tx, corpus, sampleID string) ([]withdrawalSnapshot, error) {
	rows, err := tx.Query("SELECT manifest,revoked FROM training_snapshots WHERE corpus=? ORDER BY manifest", corpus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []withdrawalSnapshot{}
	for rows.Next() {
		var snap withdrawalSnapshot
		if err = rows.Scan(&snap.Manifest, &snap.AlreadyRevoked); err != nil {
			return nil, err
		}
		affected, proof := snapshotLineage(snap.Manifest, sampleID)
		if !affected {
			continue
		}
		snap.Proof = proof
		out = append(out, snap)
	}
	return out, rows.Err()
}

// snapshotLineage returns true when the frozen membership includes sampleID or
// when the private receipt cannot establish membership. Missing or malformed
// evidence fails closed; a readable member list without the identity is proof
// that this frozen revision is unaffected.
func snapshotLineage(manifest, sampleID string) (bool, string) {
	receipt, err := readMembershipReceipt(manifest)
	if err != nil {
		return true, "unknown: " + err.Error()
	}
	seenID := false
	for _, member := range receipt {
		if strings.TrimSpace(member.ID) == "" {
			continue
		}
		seenID = true
		if member.ID == sampleID {
			return true, "member: frozen receipt names this sample"
		}
	}
	if !seenID {
		return true, "unknown: frozen receipt has no member identities"
	}
	return false, ""
}

func readMembershipReceipt(manifest string) ([]struct {
	ID string `json:"id"`
}, error) {
	dir := filepath.Dir(filepath.Dir(manifest))
	if !strings.HasPrefix(filepath.Base(dir), "prose-curated-") {
		return nil, errors.New("snapshot receipt path cannot be verified")
	}
	for _, name := range []string{"permission.json", "permission.json.withdrawn"} {
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		if err := verifyReceiptPath(path); err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New("snapshot membership receipt unreadable")
		}
		var receipt struct {
			Members []struct {
				ID string `json:"id"`
			} `json:"members"`
		}
		if json.Unmarshal(raw, &receipt) != nil || receipt.Members == nil {
			return nil, errors.New("snapshot membership receipt malformed")
		}
		return receipt.Members, nil
	}
	return nil, errors.New("snapshot membership receipt missing")
}

func verifyReceiptPath(path string) error {
	resolved, ok := safeManifestPath(path, forgeDataRoot())
	if !ok || resolved != path || !strings.HasPrefix(filepath.Base(filepath.Dir(path)), "prose-curated-") {
		return errors.New("snapshot receipt path escapes Forge storage")
	}
	return nil
}

func revokeAffectedSnapshots(tx *sql.Tx, snaps []withdrawalSnapshot) ([]string, error) {
	issues := []string{}
	for _, snap := range snaps {
		if _, err := tx.Exec("UPDATE training_snapshots SET revoked=1 WHERE manifest=?", snap.Manifest); err != nil {
			return nil, err
		}
		if issue := quarantineReceipt(snap.Manifest); issue != "" {
			issues = append(issues, issue)
		}
	}
	return issues, nil
}

// Preserve the original permission file under .withdrawn. Never overwrite an
// earlier withdrawn receipt; report the remaining cleanup instead.
func quarantineReceipt(manifest string) string {
	dir := filepath.Dir(filepath.Dir(manifest))
	if !strings.HasPrefix(filepath.Base(dir), "prose-curated-") {
		return "snapshot permission path could not be verified; database revocation recorded"
	}
	path := filepath.Join(dir, "permission.json")
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return ""
	}
	if err := verifyReceiptPath(path); err != nil {
		return "snapshot permission receipt path could not be verified; database revocation recorded"
	}
	target := path + ".withdrawn"
	if _, err := os.Lstat(target); err == nil {
		return "original withdrawn receipt already exists; retained current receipt for review"
	}
	if err := os.Rename(path, target); err != nil {
		return "could not quarantine snapshot permission receipt; verify storage access"
	}
	return ""
}

func jobsForSnapshots(tx *sql.Tx, snaps []withdrawalSnapshot) ([]withdrawalJob, error) {
	if len(snaps) == 0 {
		return []withdrawalJob{}, nil
	}
	manifests := make([]any, 0, len(snaps))
	marks := make([]string, 0, len(snaps))
	for _, snap := range snaps {
		manifests = append(manifests, snap.Manifest)
		marks = append(marks, "?")
	}
	query := "SELECT id,plan,coalesce(submitted,''),coalesce(receipt,''),manifest FROM training_jobs WHERE manifest IN (" + strings.Join(marks, ",") + ") ORDER BY id"
	rows, err := tx.Query(query, manifests...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []withdrawalJob{}
	for rows.Next() {
		var j withdrawalJob
		if err = rows.Scan(&j.ID, &j.Plan, &j.Submitted, &j.Receipt, &j.Manifest); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func detachAffectedLineage(tx *sql.Tx, jobIDs []string) ([]string, int64, error) {
	if len(jobIDs) == 0 {
		return []string{}, 0, nil
	}
	marks := placeholders(len(jobIDs))
	args := make([]any, 0, len(jobIDs))
	for _, id := range jobIDs {
		args = append(args, id)
	}
	pieces, err := listAffectedBindings(tx, marks, args)
	if err != nil {
		return nil, 0, err
	}
	allArgs := append(append([]any{}, args...), args...)
	if _, err = tx.Exec("UPDATE training_bindings SET job='',receipt='' WHERE job IN ("+marks+")", args...); err != nil {
		return nil, 0, err
	}
	if _, err = tx.Exec("UPDATE training_bindings SET prior_job='',prior_receipt='' WHERE prior_job IN ("+marks+")", args...); err != nil {
		return nil, 0, err
	}
	res, err := tx.Exec(`DELETE FROM training_binding_events WHERE json_extract(payload,'$.jobId') IN (`+marks+`) OR json_extract(payload,'$.previousJobId') IN (`+marks+`)`, allArgs...)
	if err != nil {
		return nil, 0, err
	}
	replay, _ := res.RowsAffected()
	return pieces, replay, nil
}

func listAffectedBindings(tx *sql.Tx, marks string, args []any) ([]string, error) {
	rows, err := tx.Query("SELECT piece FROM training_bindings WHERE job IN ("+marks+") OR prior_job IN ("+marks+") ORDER BY piece", append(append([]any{}, args...), args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var piece string
		if err = rows.Scan(&piece); err != nil {
			return nil, err
		}
		out = append(out, piece)
	}
	return out, rows.Err()
}

func invalidateWithdrawalReplays(tx *sql.Tx, corpus string, jobIDs []string) (int64, int64, error) {
	res, err := tx.Exec(`DELETE FROM training_actions WHERE json_extract(response,'$.digest') IS NOT NULL
 AND json_extract(response,'$.id') IN (SELECT id FROM training_imports WHERE corpus=?)`, corpus)
	if err != nil {
		return 0, 0, err
	}
	keys, _ := res.RowsAffected()
	chunks, err := tx.Exec(`DELETE FROM training_chunks WHERE batch IN (SELECT id FROM training_imports WHERE corpus=? AND committed=0)`, corpus)
	if err != nil {
		return 0, keys, err
	}
	previews, _ := chunks.RowsAffected()
	if len(jobIDs) == 0 {
		return previews, keys, nil
	}
	marks := placeholders(len(jobIDs))
	args := make([]any, 0, len(jobIDs))
	for _, id := range jobIDs {
		args = append(args, id)
	}
	jobKeys, err := tx.Exec(`DELETE FROM training_actions WHERE json_extract(response,'$.jobId') IN (`+marks+`)`, args...)
	if err != nil {
		return previews, keys, err
	}
	n, _ := jobKeys.RowsAffected()
	return previews, keys + n, nil
}

func withdrawalEvent(c *Corpus, a *Sample, snaps []withdrawalSnapshot, jobs []withdrawalJob, cleanups []withdrawalCleanup, bindings []string, previews, replayKeys int64, issues []string) object {
	jobIDs := make([]string, 0, len(jobs))
	for _, j := range jobs {
		jobIDs = append(jobIDs, j.ID)
	}
	return object{
		"corpusId": c.ID, "sampleId": a.ID, "sampleRevision": a.Revision, "sampleHash": a.Hash,
		"recorded": now(), "snapshots": snaps, "jobIds": jobIDs, "cleanups": cleanups,
		"affectedBindings": bindings, "previewsInvalidated": previews, "replayKeysInvalidated": replayKeys,
		"unresolvedCleanup": issues,
		"retention":         "Original permission receipts remain under permission.json.withdrawn; affected adapters are labeled quarantined. No draft text or original audit was erased. Withdrawal cannot erase words already generated.",
	}
}

func insertWithdrawalAudit(tx *sql.Tx, id, corpus, sample, kind string, payload any) error {
	_, err := tx.Exec("INSERT INTO training_withdrawal_audit(id,corpus,sample,kind,created,payload) VALUES(?,?,?,?,?,?)", id, corpus, sample, kind, now(), encode(payload))
	return err
}

func insertCleanupAudits(tx *sql.Tx, corpus, sample string, cleanups []withdrawalCleanup) error {
	for _, cleanup := range cleanups {
		if cleanup.ObservedAt == "" {
			cleanup.ObservedAt = now()
		}
		if err := insertWithdrawalAudit(tx, uuid.NewString(), corpus, sample, "cleanup", cleanup); err != nil {
			return err
		}
	}
	return nil
}

func withdrawalCleanupFor(db *sql.DB, jobID string) (any, bool) {
	var raw string
	err := db.QueryRow(`SELECT payload FROM training_withdrawal_audit WHERE kind='cleanup' AND json_extract(payload,'$.jobId')=? ORDER BY rowid DESC LIMIT 1`, jobID).Scan(&raw)
	if err != nil {
		return nil, false
	}
	var out object
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil, false
	}
	return out, true
}

type withdrawalDoneKey struct{}

func markWithdrawalRequest(r *http.Request) {
	if r == nil {
		return
	}
	ctx := context.WithValue(r.Context(), withdrawalDoneKey{}, true)
	*r = *r.WithContext(ctx)
}

func withdrawalAlreadyHandled(ctx context.Context) bool {
	done, _ := ctx.Value(withdrawalDoneKey{}).(bool)
	return done
}
