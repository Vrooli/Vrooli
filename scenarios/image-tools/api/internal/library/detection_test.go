package library

import (
	"errors"
	"math"
	"testing"
)

func TestDetectionAssignmentAndRevocation(t *testing.T) {
	f := newGalleryFixture(t)
	ctx, r, owner, lib := f.ctx, f.repo, f.owner, f.library
	a := f.upload("first.png", solid(t, 9), 201, nil)
	faces, err := r.SetFaceDetectionEnabled(ctx, owner, lib, true)
	if err != nil {
		t.Fatal(err)
	}
	pets, _, err := r.SetPetDetectionEnabled(ctx, owner, lib, true)
	if err != nil {
		t.Fatal(err)
	}
	var subject, pet Subject
	f.call("POST", "/subjects", `{"kind":"person","label":"Example"}`, 201, &subject)
	f.call("POST", "/subjects", `{"kind":"pet","label":"Biscuit"}`, 201, &pet)
	boxes := []FaceGeometry{{X: .1, Y: .2, Width: .3, Height: .4, Confidence: .9}}
	regions, err := r.ReplaceFaceDetections(ctx, owner, lib, a.ID, faces.Revision, "test", "1", boxes)
	if err != nil {
		t.Fatal(err)
	}
	animals := []PetDetectionGeometry{{X: .5, Y: .3, Width: .3, Height: .5, Label: " dog "}}
	found, err := r.ReplacePetDetections(ctx, owner, lib, a.ID, pets.Revision, "test", "1", "result", animals)
	if err != nil {
		t.Fatal(err)
	}
	faceID, petID := regions[0].ID, found[0].ID
	if err = r.AssignFaceSubject(ctx, "visitor", lib, a.ID, faceID, subject.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err = r.AssignFaceSubject(ctx, owner, lib, a.ID, faceID, pet.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err = r.AssignPetSubject(ctx, owner, lib, a.ID, petID, subject.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err = r.AssignFaceSubject(ctx, owner, lib, a.ID, faceID, subject.ID); err != nil {
		t.Fatal(err)
	}
	if err = r.AssignPetSubject(ctx, owner, lib, a.ID, petID, pet.ID); err != nil {
		t.Fatal(err)
	}
	nan := math.NaN()
	if _, err = r.ReplacePetDetections(ctx, owner, lib, a.ID, pets.Revision, "test", "1", "new", []PetDetectionGeometry{{Width: .5, Height: .4, Label: "pet", Confidence: &nan}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("accepted NaN score: %v", err)
	}
	if _, err = r.ReplaceFaceDetections(ctx, owner, lib, a.ID, faces.Revision, "test", "1", []FaceGeometry{{Width: nan, Height: .4}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("invalid rectangle returned %v", err)
	}
	if got, err := r.ListFaceDetections(ctx, owner, lib, a.ID); err != nil || len(got) != 1 || got[0].SubjectID != subject.ID {
		t.Fatalf("face: %+v %v", got, err)
	}
	if got, err := r.ListPetDetections(ctx, owner, lib, a.ID); err != nil || len(got) != 1 || got[0].SubjectID != pet.ID || got[0].Label != "dog" || got[0].Confidence != nil {
		t.Fatalf("pet: %+v %v", got, err)
	}
	if err = r.RemovePetSubject(ctx, owner, lib, a.ID, petID); err != nil {
		t.Fatal(err)
	}
	if err = r.RemoveFaceSubject(ctx, owner, lib, a.ID, faceID); err != nil {
		t.Fatal(err)
	}
	if err = r.RemoveFaceSubject(ctx, owner, lib, a.ID, faceID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	config, err := r.ExportConfiguration(ctx, owner, lib)
	if err != nil {
		t.Fatal(err)
	}
	config.Collection.FaceDetectionEnabled = false
	config.Collection.PetDetectionEnabled = false
	if _, err = r.ImportConfiguration(ctx, owner, lib, config, false); err != nil {
		t.Fatal(err)
	}
	if p, err := r.GetFacePolicy(ctx, owner, lib); err != nil || !p.Enabled || p.Revision != faces.Revision {
		t.Fatalf("policy changed without opt-in: %+v %v", p, err)
	}
	if _, err = r.ImportConfiguration(ctx, owner, lib, config, true); err != nil {
		t.Fatal(err)
	}
	if _, err = r.ReplaceFaceDetections(ctx, owner, lib, a.ID, faces.Revision, "test", "1", boxes); !errors.Is(err, ErrPolicyDisabled) {
		t.Fatalf("late face: %v", err)
	}
	if _, err = r.ReplacePetDetections(ctx, owner, lib, a.ID, pets.Revision, "test", "1", "result", animals); !errors.Is(err, ErrPetPolicyDisabled) {
		t.Fatalf("late pet: %v", err)
	}
	var retained int
	if err = f.db.QueryRow("SELECT (SELECT COUNT(*) FROM photo_pet_detection)+(SELECT COUNT(*) FROM photo_face_detection)").Scan(&retained); err != nil || retained != 0 {
		t.Fatalf("retained %d %v", retained, err)
	}
}

func TestPetJobBoundaries(t *testing.T) {
	f := newGalleryFixture(t)
	ctx, r, o, l := f.ctx, f.repo, f.owner, f.library
	a := f.upload("one.png", solid(t, 13), 201, nil)
	b := f.upload("two.png", solid(t, 14), 201, nil)
	p, _, err := r.SetPetDetectionEnabled(ctx, o, l, true)
	if err != nil {
		t.Fatal(err)
	}
	rev := p.Revision
	if err = r.ReservePetDetectionJob(ctx, o, l, a.ID, rev, "op"); err != nil {
		t.Fatal(err)
	}
	if err = r.BindPetDetectionJob(ctx, o, l, a.ID, rev, "op", "job"); err != nil {
		t.Fatal(err)
	}
	if err = r.TrackPetDetectionJobForCancellation(ctx, "visitor", l, a.ID, rev, "job"); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign repeated tracking returned %v", err)
	}
	if err = r.TrackPetDetectionJobForCancellation(ctx, o, l, a.ID, rev, "job"); err != nil {
		t.Fatal(err)
	}
	if err = r.TrackPetDetectionJobForCancellation(ctx, o, l, b.ID, rev, "job"); !errors.Is(err, ErrNotFound) {
		t.Errorf("job moved to another asset: %v", err)
	}
	if found, err := r.ClaimPetDetectionJob(ctx, "op", "job", b.BlobRef); !found || !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong source: %v %v", found, err)
	}
	if found, err := r.ClaimPetDetectionJob(ctx, "op", "job", a.BlobRef); !found || err != nil {
		t.Fatal(found, err)
	}
	if err = r.ReservePetDetectionJob(ctx, o, l, b.ID, rev, "later"); err != nil {
		t.Fatal(err)
	}
	_, jobs, err := r.SetPetDetectionEnabled(ctx, o, l, false)
	if err != nil || len(jobs) != 1 || jobs[0] != "job" {
		t.Fatalf("revocations: %v %v", jobs, err)
	}
	if err = r.BindPetDetectionJob(ctx, o, l, b.ID, rev, "later", "job2"); !errors.Is(err, ErrPetPolicyDisabled) {
		t.Fatal(err)
	}
	if found, err := r.ClaimPetDetectionJob(ctx, "op", "job", a.BlobRef); !found || !errors.Is(err, ErrPetPolicyDisabled) {
		t.Fatalf("revoked job: %v %v", found, err)
	}
	if err = r.ClearPetDetectionJob(ctx, "visitor", l, "job2"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err = r.ClearPetDetectionJob(ctx, o, l, "job2"); err != nil {
		t.Fatal(err)
	}
	if err = r.CompletePetDetectionJob(ctx, "op", "job"); err != nil {
		t.Fatal(err)
	}
	if p, err := r.GetPetDetectionPolicy(ctx, o, l); err != nil || p.PendingJobCount != 0 || p.Enabled {
		t.Fatalf("revocation: %+v %v", p, err)
	}
}

func TestDetectionToggleRequiresExplicitChoice(t *testing.T) {
	f := newGalleryFixture(t)
	for _, kind := range []string{"face", "pet"} {
		path := "/" + kind + "-policy"
		field := kind + "_detection_enabled"
		f.call("PUT", path, `{"`+field+`":true}`, 200, nil)
		for _, body := range []string{`{}`, `null`, `{"` + field + `":null}`, `{"` + field + `":false} {}`, `{"other":false}`, `{"` + field + `":true,"` + field + `":false}`} {
			f.call("PUT", path, body, 400, nil)
		}
		var result map[string]any
		f.call("GET", path, "", 200, &result)
		if result[field] != true {
			t.Errorf("lost %q choice: %v", field, result)
		}
	}
}
