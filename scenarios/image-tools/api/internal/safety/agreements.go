package safety

import (
	"context"
	"errors"
	"slices"

	"image-tools/internal/access"
)

type Agreement struct {
	AssetID   string `json:"asset_id"`
	SubjectID string `json:"subject_id"`
	Scope     string `json:"scope"`
	Adult     bool   `json:"adult"`
	Self      bool   `json:"self"`
}
type Note struct {
	Agreement
	RecordedAt string `json:"recorded_at"`
}

// A replaced linked file cannot reuse an old note.
func (d *Decisions) photoDigest(ctx context.Context, asset string) (string, error) {
	if !ownerControls(ctx) || d.PhotoFacts == nil || asset == "" {
		return "", access.ErrPermissionDenied
	}
	key, _, err := d.PhotoFacts(ctx, access.Owner(ctx), asset)
	if err != nil || key == "" {
		return "", access.ErrPermissionDenied
	}
	if hash := immutableDigest(key); hash != "" {
		return hash, nil
	}
	raw, err := d.read(ctx, key)
	if err != nil {
		return "", errors.New("the original photo is unavailable")
	}
	return digest(raw), nil
}

func (d *Decisions) UpdateAgreement(ctx context.Context, a Agreement, revoke bool) error {
	if !slices.Contains([]string{"likeness", "sexual"}, a.Scope) {
		return errors.New("choose one use of this photo")
	}
	if !ownerControls(ctx) || d.SubjectLinked == nil {
		return access.ErrPermissionDenied
	}
	owner := access.Owner(ctx)
	ok, err := d.SubjectLinked(ctx, owner, a.AssetID, a.SubjectID)
	if err != nil || !ok {
		return access.ErrPermissionDenied
	}
	if revoke {
		_, err = d.DB.ExecContext(ctx, `DELETE FROM safety_agreements WHERE owner_key=? AND asset_id=? AND subject_id=? AND scope=?`, owner, a.AssetID, a.SubjectID, a.Scope)
		return err
	}
	if a.Scope == "sexual" && !a.Adult {
		return errors.New("this use needs separate permission from a named adult")
	}
	hash, err := d.photoDigest(ctx, a.AssetID)
	if err != nil {
		return err
	}
	_, err = d.DB.ExecContext(ctx, `INSERT INTO safety_agreements(owner_key,asset_id,subject_id,digest,scope,adult,self,actor)
      VALUES(?,?,?,?,?,?,?,'owner') ON CONFLICT(owner_key,asset_id,subject_id,scope)
      DO UPDATE SET digest=excluded.digest,adult=excluded.adult,self=excluded.self,recorded_at=excluded.recorded_at`, owner, a.AssetID, a.SubjectID, hash, a.Scope, a.Adult, a.Self)
	return err
}

func (d *Decisions) Agreements(ctx context.Context, asset string) ([]Note, error) {
	hash, err := d.photoDigest(ctx, asset)
	if err != nil {
		return nil, err
	}
	rows, err := d.DB.QueryContext(ctx, `SELECT asset_id,subject_id,scope,adult,self,recorded_at
      FROM safety_agreements WHERE owner_key=? AND asset_id=? AND digest=? ORDER BY subject_id,scope`, access.Owner(ctx), asset, hash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := []Note{}
	for rows.Next() {
		var n Note
		if err := rows.Scan(&n.AssetID, &n.SubjectID, &n.Scope, &n.Adult, &n.Self, &n.RecordedAt); err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, rows.Err()
}

// Recompute both answers for the current named people every time. A deleted
// agreement cannot survive in a derived picture or an old decision receipt.
func (d *Decisions) applyAgreements(ctx context.Context, hash string, f Facts, o *Origin) error {
	if f["person.real"] == "no" {
		return nil
	}
	f["person.agreed"] = "no"
	f["person.agreed_sexual"] = "no"
	if d.PeopleByHash == nil {
		return nil
	}
	people, err := d.PeopleByHash(ctx, access.Owner(ctx), hash)
	if err != nil {
		return err
	}
	if len(people) > 0 {
		o.People = addUnique(o.People, hash)
		f["person.real"] = "yes"
	} else if len(o.People) == 0 {
		o.Unnamed = true
	}
	if o.Unnamed || len(o.People) == 0 {
		return nil
	}
	return d.checkSubjects(ctx, f, o.People, hash, people)
}

// The current photo's assignments are already known. Re-read the named
// people on every other source and require both scopes independently.
func (d *Decisions) checkSubjects(ctx context.Context, f Facts, sources []string, hash string, people map[string][]string) error {
	var err error
	ordinary, adult := true, true
	for _, source := range sources {
		assignments := people
		if source != hash {
			assignments, err = d.PeopleByHash(ctx, access.Owner(ctx), source)
			if err != nil {
				return err
			}
		}
		l, a, err := d.sourceAgreements(ctx, source, assignments)
		if err != nil {
			return err
		}
		ordinary = ordinary && l
		adult = adult && a
	}
	f["person.agreed"] = yes(ordinary)
	f["person.agreed_sexual"] = yes(adult)
	return nil
}

// Fetch the notes for one source together, even when a photo names many
// people. Missing subjects can never establish an agreement.
func (d *Decisions) sourceAgreements(ctx context.Context, source string, people map[string][]string) (bool, bool, error) {
	if len(people) == 0 {
		return false, false, nil
	}
	rows, err := d.DB.QueryContext(ctx, `SELECT asset_id,subject_id,scope FROM safety_agreements
        WHERE owner_key=? AND digest=? AND (scope='likeness' OR adult=1)`, access.Owner(ctx), source)
	if err != nil {
		return false, false, err
	}
	defer rows.Close()
	type entry struct{ asset, subject, scope string }
	notes := map[entry]bool{}
	for rows.Next() {
		var note entry
		if err := rows.Scan(&note.asset, &note.subject, &note.scope); err != nil {
			return false, false, err
		}
		notes[note] = true
	}
	ordinary, adult := true, true
	for asset, subjects := range people {
		if len(subjects) == 0 {
			return false, false, nil
		}
		for _, person := range subjects {
			ordinary = ordinary && notes[entry{asset, person, "likeness"}]
			adult = adult && notes[entry{asset, person, "sexual"}]
		}
	}
	return ordinary, adult, rows.Err()
}
