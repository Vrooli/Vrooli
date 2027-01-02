package safety

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"image-tools/internal/access"
)

func (d *Decisions) release(ctx context.Context, e *execution, raw []byte, key string) (Answer, []byte, error) {
	hash := digest(raw)
	obs, err := d.resultObservations(ctx, e, raw, hash)
	if err != nil {
		return Answer{}, nil, err
	}
	f, a, err := d.releaseDecision(ctx, e, obs)
	if err != nil {
		return a, nil, err
	}
	if a.Private {
		f["picture.private"] = "yes"
	}
	origin, err := e.provenance(ctx, f, a.ID)
	if err != nil {
		return Answer{}, nil, err
	}
	if err := d.remember(ctx, hash, f, origin); err != nil {
		return Answer{}, nil, err
	}
	if e.visual && !e.video {
		raw, err = d.publishMark(ctx, key, raw, f, origin)
		if err != nil {
			return Answer{}, nil, err
		}
		hash = digest(raw)
	}
	if err := d.finishBlob(ctx, e, key, hash, a.ID); err != nil {
		return Answer{}, nil, err
	}
	return a, raw, nil
}

// A long job must not publish on a permission the owner withdrew while it
// ran. Keep the more restrictive value at either end of the execution.
func (d *Decisions) releaseDecision(ctx context.Context, e *execution, obs Facts) (Facts, Answer, error) {
	f := e.facts("after", obs)
	settings, err := d.Settings(ctx)
	if err != nil {
		return nil, Answer{}, err
	}
	f.restrict(settings.facts(ctx, Use{}), "set.away", "set.adult", "use.adult", "use.sell", "use.host", "use.public")
	origin := e.origin
	if len(origin.People) > 0 {
		fresh := maps.Clone(f)
		if err := d.applyAgreements(ctx, origin.People[0], fresh, &origin); err != nil {
			return nil, Answer{}, err
		}
		f.restrict(fresh, "person.agreed", "person.agreed_sexual")
	}
	if err := d.refreshPrivacy(ctx, origin.Parents, f); err != nil {
		return nil, Answer{}, err
	}
	answer := Decide(f)
	answer.Cover = ShowCover(f)
	answer.Private = f["picture.private"] == "yes" || slices.Contains(answer.Must, "private")
	a, err := d.record(ctx, e.op, e.job, f, answer)
	if err != nil {
		return nil, Answer{}, err
	}
	return f, a, a.Err()
}

func (d *Decisions) refreshPrivacy(ctx context.Context, parents []string, f Facts) error {
	if d.PhotoFactsByHash == nil || f["picture.private"] == "yes" {
		return nil
	}
	for _, hash := range parents {
		source, err := d.PhotoFactsByHash(ctx, access.Owner(ctx), hash)
		if err != nil {
			return err
		}
		if source["picture.private"] == "yes" {
			f["picture.private"] = "yes"
			break
		}
	}
	return nil
}

func (d *Decisions) resultObservations(ctx context.Context, e *execution, raw []byte, hash string) (Facts, error) {
	e.mu.Lock()
	obs := e.observed[hash]
	if obs == nil {
		obs = e.frames
	}
	e.mu.Unlock()
	if obs != nil {
		return obs, nil
	}
	// Plain arithmetic and analysis preserve source observations.
	if !e.visual || !slices.Contains([]string{"make", "mend", "teach"}, e.act) {
		return e.facts("before", nil), nil
	}
	if e.video {
		return nil, errors.New("missing result frame checks")
	}
	measured, err := d.checkResult(ctx, e.before, raw)
	if err != nil {
		var failure *ReviewError
		if !errors.As(err, &failure) {
			err = &ReviewError{Kind: ReasonReviewerUnavailable, Cause: err}
		}
		return nil, fmt.Errorf("checking the result: %w", err)
	}
	return measured, nil
}

func (e *execution) provenance(ctx context.Context, f Facts, id string) (Origin, error) {
	origin := e.origin
	origin.Models = slices.Clone(origin.Models)
	for _, asset := range e.artifacts {
		h := asset.Hash
		if asset.InstalledHash != nil {
			actual, err := asset.InstalledHash(ctx)
			if err != nil {
				return Origin{}, fmt.Errorf("read installed artifact: %w", err)
			}
			h = cmp.Or(actual, h)
		}
		h = strings.TrimPrefix(h, "sha256:")
		if validDigest(h) {
			origin.Models = addUnique(origin.Models, h)
		}
	}
	describe(&origin, f)
	origin.DecisionID = id
	return origin, nil
}

// BeginBlob is called before an output key becomes visible in storage.
// Even a known key cannot be opened outside the producing run until release.
func (d *Decisions) BeginBlob(ctx context.Context, key string) error {
	e := current(ctx)
	if e == nil || e.job == "" || !strings.HasPrefix(key, "out/") {
		return nil
	}
	_, err := d.DB.ExecContext(ctx, "INSERT INTO safety_releases(owner_key,blob_key,pending_id) VALUES(?,?,?) ON CONFLICT(owner_key,blob_key) DO UPDATE SET pending_id=excluded.pending_id,decision_id='',digest=''", access.Owner(ctx), key, e.before)
	if err == nil {
		e.mu.Lock()
		e.pending[key] = true
		e.mu.Unlock()
	}
	return err
}

// Release only the key staged by this execution. Keep it pending for
// cleanup on any failure, including an absent or stale staging record.
func (d *Decisions) finishBlob(ctx context.Context, e *execution, key, hash, decision string) error {
	if key == "" {
		return nil
	} // An instant result is retained by content digest.
	res, err := d.DB.ExecContext(ctx, `UPDATE safety_releases SET digest=?,decision_id=?
        WHERE owner_key=? AND blob_key=? AND pending_id=?`, hash, decision, access.Owner(ctx), key, e.before)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("missing staged output")
	}
	e.mu.Lock()
	delete(e.pending, key)
	e.mu.Unlock()
	return nil
}

// Started reports whether admission already established a before decision for
// this job. Simply having a request-scoped service is insufficient.
func (d *Decisions) Started(ctx context.Context, id, op string) bool {
	e := current(ctx)
	return FromContext(ctx) == d && e != nil && e.before != "" && e.job == id && e.op == op
}

// DiscardPending runs even after runner cancellation. It can only remove new
// output keys written during this execution. Originals never enter this set.
func (d *Decisions) DiscardPending(ctx context.Context) error {
	e := current(ctx)
	if e == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	var cleanup error
	for key := range e.pending {
		if err := d.Blobs.Delete(ctx, key); err != nil {
			cleanup = errors.Join(cleanup, err)
			continue
		}
		delete(e.pending, key)
	}
	return cleanup
}

func (d *Decisions) ReadBlob(ctx context.Context, key string) error {
	// In Guest view the access layer admits only library requests. The
	// library revalidates privacy and covers before reading a thumbnail.
	if !strings.HasPrefix(key, "out/") || access.Guest(ctx) && strings.HasPrefix(key, "out/photo-thumbnails/") {
		return nil
	}
	var id, decision, hash string
	err := d.DB.QueryRowContext(ctx, "SELECT pending_id,decision_id,digest FROM safety_releases WHERE owner_key=? AND blob_key=?", access.Owner(ctx), key).Scan(&id, &decision, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return d.readUnstaged(ctx, key)
	}
	if err != nil {
		return err
	}
	if e := current(ctx); e != nil && e.before == id {
		return nil
	}
	if decision == "" {
		return errors.New("unreleased output")
	}
	if ownerControls(ctx) {
		return nil
	}
	return d.mayShow(ctx, hash)
}

// Instant results use the final, marked content hash. Older opaque
// results have no receipt and are owner-only.
func (d *Decisions) readUnstaged(ctx context.Context, key string) error {
	if ownerControls(ctx) {
		return nil
	}
	hash, _, _ := strings.Cut(strings.TrimPrefix(key, "out/"), ".")
	if !validDigest(hash) {
		return access.ErrPermissionDenied
	}
	return d.mayShow(ctx, hash)
}

func (d *Decisions) mayShow(ctx context.Context, hash string) error {
	f, _, err := d.origin(ctx, hash)
	if err != nil || f == nil {
		return errors.New("missing decision facts")
	}
	if access.Guest(ctx) && (f["picture.private"] == "yes" || ShowCover(f)) {
		return access.ErrPermissionDenied
	}
	s, err := d.Settings(ctx)
	if err != nil {
		return err
	}
	settings := s.facts(ctx, Use{})
	maps.Copy(settings, f)
	f = settings
	f["act"] = "show"
	return Decide(f).Err()
}

func (d *Decisions) FinishJob(ctx context.Context, ref string, meta map[string]string) (map[string]string, error) {
	e := current(ctx)
	if e == nil {
		return meta, nil
	}
	if meta == nil {
		meta = map[string]string{}
	}
	meta["decision_id"] = e.before
	refs := addUnique(nil, ref)
	for _, key := range strings.Split(meta["result_refs"], ",") {
		refs = addUnique(refs, strings.TrimSpace(key))
	}
	for _, key := range refs {
		if !strings.HasPrefix(key, "out/") {
			if e.visual {
				return nil, errors.New("missing retained result")
			}
			continue
		}
		raw, err := d.read(ctx, key)
		if err != nil {
			return nil, err
		}
		a, _, err := d.release(ctx, e, raw, key)
		if err != nil {
			return nil, err
		}
		a.addMeta(meta, key == ref)
	}
	return meta, nil
}

// A job exposes the primary receipt and the union of restrictions across
// all variations. The same fields describe a single instant result.
func (a Answer) addMeta(meta map[string]string, primary bool) {
	if primary {
		meta["decision_id"] = a.ID
	}
	if a.Cover {
		meta["cover"] = "true"
	}
	if a.Private {
		meta["private"] = "true"
	}
}

// ResultMeta projects the release receipt for an instant edit. A failed
// lookup may hide a file but can never remove a required cover.
func ResultMeta(ctx context.Context, raw []byte, decision string) map[string]string {
	m := map[string]string{}
	a := Answer{ID: decision}
	if d := FromContext(ctx); d != nil && d.DB != nil && decision != "" {
		f, err := d.Lookup(ctx, digest(raw))
		missing := err != nil || f == nil
		a.Cover = missing || ShowCover(f)
		a.Private = missing || f["picture.private"] == "yes"
	}
	a.addMeta(m, true)
	return m
}
