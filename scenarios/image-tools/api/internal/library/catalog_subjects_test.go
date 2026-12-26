package library

import (
	"fmt"
	"testing"
)

// Only geometry is needed to exercise region assignments. No detector or
// personal media is used, and a photo can be linked by a region alone.
func (f *galleryFixture) region(asset string, subject Subject) func() string {
	f.t.Helper()
	r, ctx, owner, lib := f.repo, f.ctx, f.owner, f.library
	if subject.Kind == "pet" {
		policy, _, err := r.SetPetDetectionEnabled(ctx, owner, lib, true)
		f.must(err)
		items, err := r.ReplacePetDetections(ctx, owner, lib, asset, policy.Revision, "test", "1", "local", []PetDetectionGeometry{{Width: .2, Height: .3, Label: "dog"}})
		f.must(err)
		f.must(r.AssignPetSubject(ctx, owner, lib, asset, items[0].ID, subject.ID))
		return func() string {
			rows, err := r.ListPetDetections(ctx, owner, lib, asset)
			f.must(err)
			if len(rows) == 0 {
				return ""
			}
			return rows[0].SubjectID
		}
	}
	policy, err := r.SetFaceDetectionEnabled(ctx, owner, lib, true)
	f.must(err)
	items, err := r.ReplaceFaceDetections(ctx, owner, lib, asset, policy.Revision, "test", "1", []FaceGeometry{{Width: .2, Height: .3, Confidence: 1}})
	f.must(err)
	f.must(r.AssignFaceSubject(ctx, owner, lib, asset, items[0].ID, subject.ID))
	return func() string {
		rows, err := r.ListFaceDetections(ctx, owner, lib, asset)
		f.must(err)
		if len(rows) == 0 {
			return ""
		}
		return rows[0].SubjectID
	}
}

func TestCatalogSubjectRegionTransfers(t *testing.T) {
	for _, kind := range []string{"person", "pet"} {
		t.Run(kind, func(t *testing.T) {
			f := newGalleryFixture(t)
			a := f.upload("a.png", solid(t, 57), 201, nil)
			b := f.upload("b.png", solid(t, 58), 201, nil)
			c := f.upload("c.png", solid(t, 59), 201, nil)
			var s Subject
			f.call("POST", "/subjects", fmt.Sprintf(`{"kind":%q,"label":"Scout"}`, kind), 201, &s)
			subject := "/subjects/" + s.ID
			assignment := "/assets/" + a.ID + "/subjects/" + s.ID
			split := fmt.Sprintf(`{"asset_ids":[%q,%q],"label":"Robin"}`, a.ID, b.ID)
			f.call("POST", subject+"/split", split, 404, nil)
			f.call("PUT", assignment, "", 204, nil)
			f.audit("subject_asset_assigned", a.ID, s.ID, 0, "")
			link := f.region(b.ID, s)
			both := fmt.Sprintf(`{"asset_ids":[%q,%q]}`, a.ID, c.ID)
			f.changed("POST", subject+"/assets/batch", both, "assigned_count", 1)
			var result SubjectSplitResult
			f.call("POST", subject+"/split", split, 201, &result)
			target := result.Subject.ID
			f.audit("subject_split", s.ID, target, 2, kind)
			if result.MovedPhotoCount != 2 || result.MovedRegionCount != 1 || link() != target {
				t.Fatalf("split %+v region=%q", result, link())
			}
			f.expectSubjects(a.ID, target)
			f.expectSubjects(b.ID, target)
			f.expectSubjects(c.ID, s.ID)
			f.call("DELETE", assignment, "", 404, nil)
			// Merging onto a group that already contains a must keep it exactly once.
			f.call("PUT", assignment, "", 204, nil)
			f.call("POST", "/subjects/"+target+"/merge", fmt.Sprintf(`{"target_subject_id":%q}`, s.ID), 200, nil)
			f.audit("subject_merged", target, s.ID, 0, kind)
			if link() != s.ID {
				t.Fatalf("region still on %s", link())
			}
			f.expectSubjects(a.ID, s.ID)
			f.expectSubjects(b.ID, s.ID)
			f.call("DELETE", assignment, "", 204, nil)
			f.audit("subject_asset_removed", a.ID, s.ID, 0, "")
			f.changed("POST", subject+"/assets/batch-remove", both, "removed_count", 1)
			f.changed("POST", subject+"/assets/batch-remove", both, "removed_count", 0)
			f.call("DELETE", subject, "", 204, nil)
			if link() != "" {
				t.Fatal("forgotten region retained")
			}
			f.expectSubjects(b.ID)
		})
	}
}

func (f *galleryFixture) expectSubjects(asset string, ids ...string) {
	f.t.Helper()
	var result struct{ Subjects []Subject }
	f.call("GET", "/assets/"+asset+"/subjects", "", 200, &result)
	if len(result.Subjects) != len(ids) {
		f.t.Fatalf("got %+v, expected %v", result, ids)
	}
	for i, id := range ids {
		if result.Subjects[i].ID != id {
			f.t.Fatalf("unexpected subject %+v", result.Subjects[i])
		}
	}
}

func TestCatalogSubjectNamesAndKinds(t *testing.T) {
	f := newGalleryFixture(t)
	var a, b, pet Subject
	f.call("POST", "/subjects", `{"kind":"person","label":"Piña"}`, 201, &a)
	f.call("POST", "/subjects", `{"kind":"person","label":" PIN\u0303A "}`, 201, &b)
	f.call("POST", "/subjects", `{"kind":"pet","label":"Piña"}`, 201, &pet)
	if a.ID != b.ID || a.ID == pet.ID {
		t.Fatalf("identities %s %s %s", a.ID, b.ID, pet.ID)
	}
	path := "/subjects/" + a.ID + "/merge"
	for _, invalid := range []string{a.ID, pet.ID, ""} {
		f.call("POST", path, fmt.Sprintf(`{"target_subject_id":%q}`, invalid), 400, nil)
	}
	f.call("POST", path, `{"target_subject_id":"missing"}`, 404, nil)
	f.call("POST", "/subjects", `{"kind":"pet","label":"bad\u0000label"}`, 400, nil)
	f.call("DELETE", "/subjects/"+a.ID, "", 204, nil)
	f.call("DELETE", "/subjects/"+a.ID, "", 404, nil)
}
