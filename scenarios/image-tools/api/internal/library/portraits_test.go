package library

import (
	"testing"
)

func TestGalleryForgetRetiresRegionsAndPendingAnalysis(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("tree.png", solid(t, 1), 201, nil)
	policy, err := f.repo.SetFaceDetectionEnabled(f.ctx, f.owner, f.library, true)
	if err != nil {
		t.Fatal(err)
	}
	faces, err := f.repo.ReplaceFaceDetections(f.ctx, f.owner, f.library, a.ID, policy.Revision, "test", "1", []FaceGeometry{{X: .2, Y: .2, Width: .5, Height: .5, Confidence: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var subject Subject
	f.call("POST", "/subjects", `{"kind":"person","label":"Example"}`, 201, &subject)
	if err = f.repo.AssignFaceSubject(f.ctx, f.owner, f.library, a.ID, faces[0].ID, subject.ID); err != nil {
		t.Fatal(err)
	}
	f.call("DELETE", "/subjects/"+subject.ID, "", 204, nil)
	var n int
	if err = f.db.QueryRow("SELECT (SELECT count(*) FROM photo_face_detection)+(SELECT count(*) FROM photo_analysis WHERE looker='faces' AND state='pending')").Scan(&n); err != nil || n != 0 {
		t.Fatalf("retained detections or pending work: %d %v", n, err)
	}
	f.list("q=Example", 0)
}

func TestGalleryPortraitUsesFirstAssignmentAndManualCrop(t *testing.T) {
	f := newGalleryFixture(t)
	first := f.upload("first.png", solid(t, 1), 201, nil)
	second := f.upload("second.png", solid(t, 2), 201, nil)
	other := f.upload("other.png", solid(t, 3), 201, nil)
	var subject Subject
	f.call("POST", "/subjects", `{"kind":"person","label":"Kofi"}`, 201, &subject)
	for _, a := range []Asset{first, second} {
		f.call("PUT", "/assets/"+a.ID+"/subjects/"+subject.ID, "", 204, nil)
	}
	type portrait struct {
		Cover  string        `json:"cover_asset_id"`
		Region *FaceGeometry `json:"cover_region"`
	}
	check := func(a Asset, wantRegion bool) {
		t.Helper()
		var result struct{ Subjects []portrait }
		f.call("GET", "/subjects", "", 200, &result)
		if len(result.Subjects) != 1 || result.Subjects[0].Cover != a.ID || (result.Subjects[0].Region != nil) != wantRegion {
			t.Fatalf("portrait=%+v, want %s, region=%t", result, a.ID, wantRegion)
		}
		if wantRegion {
			r := result.Subjects[0].Region
			if r.X != .2 || r.Y != .3 || r.Width != .4 || r.Height != .5 {
				t.Fatal(r)
			}
		}
	}
	linked := func(owner string, want bool) {
		t.Helper()
		got, err := f.repo.SubjectLinked(f.ctx, owner, first.ID, subject.ID)
		if err != nil || got != want {
			t.Fatalf("association for %s = %v, want %v, err=%v", owner, got, want, err)
		}
	}
	linked(f.owner, true)
	linked("different-owner", false)
	check(first, false)
	endpoint := "/subjects/" + subject.ID + "/cover"
	f.call("PUT", endpoint, `{"asset_id":"`+other.ID+`"}`, 404, nil)
	f.call("PUT", endpoint, `{"asset_id":"`+second.ID+`","region":{"x":0.7,"y":0.3,"width":0.4,"height":0.5}}`, 400, nil)
	var saved struct{ Subject portrait }
	f.call("PUT", endpoint, `{"asset_id":"`+second.ID+`","region":{"x":0.2,"y":0.3,"width":0.4,"height":0.5}}`, 200, &saved)
	if saved.Subject.Cover != second.ID || saved.Subject.Region == nil {
		t.Fatal(saved)
	}
	check(second, true)
	f.call("PUT", "/assets/"+second.ID+"/private", `{"private":true}`, 200, nil)
	check(first, false)
	f.call("PUT", "/assets/"+second.ID+"/private", `{"private":false}`, 200, nil)
	check(second, true)
	f.call("PUT", endpoint, `{"asset_id":""}`, 200, nil)
	check(first, false)
	policy, err := f.repo.SetFaceDetectionEnabled(f.ctx, f.owner, f.library, true)
	if err != nil {
		t.Fatal(err)
	}
	detections, err := f.repo.ReplaceFaceDetections(f.ctx, f.owner, f.library, first.ID, policy.Revision, "test", "1", []FaceGeometry{{X: .2, Y: .3, Width: .4, Height: .5, Confidence: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.AssignFaceSubject(f.ctx, f.owner, f.library, first.ID, detections[0].ID, subject.ID); err != nil {
		t.Fatal(err)
	}
	check(first, true)
	f.call("PUT", endpoint, `{"asset_id":"`+second.ID+`","region":{"x":0.2,"y":0.3,"width":0.4,"height":0.5}}`, 200, nil)
	f.call("DELETE", "/subjects/"+subject.ID, "", 204, nil)
	linked(f.owner, false)
	var rows int
	if err = f.db.QueryRow("SELECT COUNT(*) FROM photo_subject_cover").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("retained %d portraits: %v", rows, err)
	}
}

func TestForgetRevokesControlledSnapshotsAndPreventsLateMatching(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("sample.png", solid(t, 2), 201, nil)
	var subject Subject
	f.call("POST", "/subjects", `{"kind":"person","label":"River"}`, 201, &subject)
	f.call("PUT", "/assets/"+a.ID+"/subjects/"+subject.ID, "", 204, nil)
	policy, err := f.repo.SetFaceDetectionEnabled(f.ctx, f.owner, f.library, true)
	if err != nil {
		t.Fatal(err)
	}
	boxes := []FaceGeometry{{X: .125, Y: .125, Width: .25, Height: .375, Confidence: .8}}
	faces, err := f.repo.ReplaceFaceDetections(f.ctx, f.owner, f.library, a.ID, policy.Revision, "test", "v1", boxes)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.AssignFaceSubject(f.ctx, f.owner, f.library, a.ID, faces[0].ID, subject.ID); err != nil {
		t.Fatal(err)
	}
	f.call("PUT", "/subjects/"+subject.ID+"/cover", `{"asset_id":"`+a.ID+`","region":{"x":0.125,"y":0.125,"width":0.25,"height":0.375}}`, 200, nil)
	var snapshot struct{ Run PhotoDataExportRun }
	f.call("POST", "/data-exports", "{}", 201, &snapshot)
	f.call("GET", "/data-exports/"+snapshot.Run.ID+"/records", "", 200, nil)

	before := f.call("GET", "/backup", "", 200, nil)
	restored := newGalleryFixture(t)
	restored.req("POST", "/restore", before.Body, "application/zip", 200, nil)
	var people struct{ Subjects []Subject }
	restored.call("GET", "/subjects", "", 200, &people)
	if len(people.Subjects) != 1 || people.Subjects[0].CoverAssetID != a.ID || people.Subjects[0].CoverRegion != nil {
		t.Fatalf("crop leaked into backup: %+v", people)
	}

	f.call("DELETE", "/subjects/"+subject.ID, "", 204, nil)
	f.call("GET", "/data-exports/"+snapshot.Run.ID+"/records", "", 404, nil)
	if _, err = f.repo.ReplaceFaceDetections(f.ctx, f.owner, f.library, a.ID, policy.Revision, "test", "v1", boxes); err == nil {
		t.Fatal("an in-flight worker restored forgotten geometry")
	}
	var count int
	if err = f.db.QueryRow(`SELECT (SELECT count(*) FROM photo_face_detection)+(SELECT count(*) FROM photo_subject_cover)+(SELECT count(*) FROM photo_data_export_record)`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("retained %d observations: %v", count, err)
	}
	after := f.call("GET", "/backup", "", 200, nil)
	empty := newGalleryFixture(t)
	empty.req("POST", "/restore", after.Body, "application/zip", 200, nil)
	empty.call("GET", "/subjects", "", 200, &people)
	if len(people.Subjects) != 0 {
		t.Fatalf("restored forgotten subject: %+v", people)
	}
	empty.list("q=River", 0)
}
