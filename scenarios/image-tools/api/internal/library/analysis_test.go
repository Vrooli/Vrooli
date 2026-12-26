package library

import (
	"context"
	"strings"
	"testing"
)

func TestGalleryAnalysisStartsPausesAndResumes(t *testing.T) {
	f := newGalleryFixture(t)
	f.upload("tree.png", solid(t, 1), 201, nil)
	var progress struct {
		Paused                         bool
		Pending, Running, Done, Failed int
	}
	f.call("GET", "/analysis", "", 200, &progress)
	if progress.Pending < 3 {
		t.Fatal(progress)
	}
	f.call("POST", "/analysis", `{"action":"pause"}`, 200, &progress)
	if !progress.Paused {
		t.Fatal("queue not paused")
	}
	f.call("POST", "/analysis", `{"action":"resume"}`, 200, &progress)
	if progress.Paused {
		t.Fatal("queue not resumed")
	}
}

func TestGalleryTidyReportsOnlyVisiblePictures(t *testing.T) {
	f := newGalleryFixture(t)
	f.upload("beach.png", solid(t, 1), 201, nil)
	f.upload("similar.png", solid(t, 2), 201, nil)
	secret := f.upload("secret.png", solid(t, 3), 201, nil)
	f.call("PUT", "/assets/"+secret.ID+"/private", `{"private":true}`, 200, nil)
	if _, err := f.db.Exec("UPDATE photo_asset SET visual_hash='fe00aa01',sharpness=0.1"); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Groups []struct {
			Reason string
			Assets []Asset
		}
	}
	f.call("GET", "/tidy", "", 200, &result)
	if len(result.Groups) != 2 || len(result.Groups[0].Assets) != 2 {
		t.Fatalf("want one similar and one blurry group: %+v", result)
	}
}

func TestGalleryLookersResumeAndIndexTextLocally(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("tree.png", solid(t, 1), 201, nil)
	if _, err := f.db.Exec("UPDATE photo_analysis SET state='running' WHERE looker='words'"); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.prepareAnalysis(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.h.Local.Words = func(context.Context, []byte) (string, error) { return "wave", nil }
	f.h.Local.Things = func(context.Context, Asset) ([]string, error) { return []string{"coral"}, nil }
	f.h.check = func(context.Context, []byte) (map[string]string, error) {
		return map[string]string{"picture.sexual": "no", "person.young": "unseen"}, nil
	}
	f.h.Local.Busy = func(context.Context) bool { return true }
	if ran, err := f.h.processNext(f.ctx); err != nil || ran {
		t.Fatalf("ran while busy: %t %v", ran, err)
	}
	f.h.Local.Busy = nil
	for range len(lookers) + 1 {
		ran, err := f.h.processNext(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !ran {
			break
		}
	}
	var state AnalysisStatus
	f.call("GET", "/analysis", "", 200, &state)
	if state.Done != len(lookers)-1 || state.Pending+state.Failed+state.Running != 0 {
		t.Fatalf("unexpected work: %+v", state)
	}
	if got := f.list("q=wave+coral", 1)[0]; got.ID != a.ID || got.VisualHash == "" {
		t.Fatal(got)
	}
	if err := f.repo.prepareAnalysis(f.ctx); err != nil {
		t.Fatal(err)
	}
	if ran, err := f.h.processNext(f.ctx); err != nil || ran {
		t.Fatalf("reran work after clean restart: %t %v", ran, err)
	}
}

type observationFixture struct {
	t     *testing.T
	calls int
}

func (o *observationFixture) SubmitStoredAIJob(_ context.Context, ref, id, op, model string) (StoredAIJob, error) {
	if ref == "" || id == "" || op != "object_detection" || model != objectModel {
		o.t.Fatal(ref, id, op, model)
	}
	o.calls++
	return StoredAIJob{JobID: "local", ModelID: model}, nil
}
func (o *observationFixture) VerifyObjectDetectionJob(_ context.Context, id, input, model string) (string, string, error) {
	if id != "local" || model != objectModel || input == "" {
		o.t.Fatal(id, input, model)
	}
	return "v1", "out/object-labels", nil
}
func (o *observationFixture) Cancel(context.Context, string) error { return nil }
func (o *observationFixture) DetectFaces(context.Context, []byte) (FaceDetectionOutput, error) {
	return FaceDetectionOutput{DetectorID: "test", DetectorRev: "v1", Faces: []FaceGeometry{{X: .2, Y: .2, Width: .25, Height: .25, Confidence: 1}}}, nil
}

func TestGalleryAdmittedObjectsAndOptInPeople(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("frame.png", solid(t, 3), 201, nil)
	local := &observationFixture{t: t}
	h := f.h
	h.jobSubmitter, h.objectJobVerifier, h.jobCanceler, h.faceDetector = local, local, local, local
	h.Local.Things = h.ObserveObjects
	h.Local.Wait = func(context.Context, string) error { return nil }
	if _, err := h.ObserveObjects(f.ctx, a); err != errUnavailable || local.calls != 0 {
		t.Fatal("unavailable model submitted", err)
	}
	h.Local.Installed = func(id string) bool { return id == objectModel }
	if err := h.blobs.Put(f.ctx, "out/object-labels", strings.NewReader(`{"objects":[{"label":"cat","box":[4,3,12,9]},{"label":"boat","box":[0,0,8,5]}]}`), "application/json"); err != nil {
		t.Fatal(err)
	}
	if err := h.readThings(f.ctx, f.owner, a); err != nil {
		t.Fatal(err)
	}
	f.list("q=boat", 1)
	var geometry int
	if err := f.db.QueryRow("SELECT count(*) FROM photo_pet_detection").Scan(&geometry); err != nil || geometry != 0 {
		t.Fatal("boxes stored without opt-in", err)
	}
	if _, _, err := f.repo.SetPetDetectionEnabled(f.ctx, f.owner, f.library, true); err != nil {
		t.Fatal(err)
	}
	if err := h.readThings(f.ctx, f.owner, a); err != nil {
		t.Fatal(err)
	}
	pets, err := f.repo.ListPetDetections(f.ctx, f.owner, f.library, a.ID)
	if err != nil || len(pets) != 1 || pets[0].Label != "cat" || pets[0].Width != .5 {
		t.Fatal(pets, err)
	}
	if err = h.readFaces(f.ctx, f.owner, a); err != ErrPolicyDisabled {
		t.Fatal(err)
	}
	if _, err = f.repo.SetFaceDetectionEnabled(f.ctx, f.owner, f.library, true); err != nil {
		t.Fatal(err)
	}
	if err = h.readFaces(f.ctx, f.owner, a); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow("SELECT count(*) FROM photo_face_detection").Scan(&geometry); err != nil || geometry != 1 {
		t.Fatal(geometry, err)
	}
}

func TestGalleryAnimalRegionsUseDisplayCoordinates(t *testing.T) {
	_, boxes, err := readObjectLabels(strings.NewReader(`{"detections":[{"label":"dog","box":[0.125,0.25,0.375,0.5]}]}`), Asset{Orientation: 6})
	if err != nil || len(boxes) != 1 || boxes[0].X != .5 || boxes[0].Y != .125 || boxes[0].Width != .25 || boxes[0].Height != .25 {
		t.Fatalf("expected an upright region, got %+v (%v)", boxes, err)
	}
}

func TestGalleryPetOptInIncludesExistingPhotos(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("dog.png", solid(t, 2), 201, nil)
	for range 2 {
		if _, err := f.db.Exec("UPDATE photo_analysis SET state='done' WHERE asset_id=? AND looker='things'", a.ID); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.repo.SetPetDetectionEnabled(f.ctx, f.owner, f.library, true); err != nil {
			t.Fatal(err)
		}
		var state string
		if err := f.db.QueryRow("SELECT state FROM photo_analysis WHERE asset_id=? AND looker='things'", a.ID).Scan(&state); err != nil || state != "pending" {
			t.Fatalf("prior photo excluded after opt-in: %q %v", state, err)
		}
		if _, _, err := f.repo.SetPetDetectionEnabled(f.ctx, f.owner, f.library, false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnalysisPauseBetweenSelectionAndClaim(t *testing.T) {
	f := newGalleryFixture(t)
	f.upload("a.png", solid(t, 1), 201, nil)
	f.h.Local.Busy = func(ctx context.Context) bool {
		if _, err := f.repo.Analysis(ctx, f.owner, f.library, "pause"); err != nil {
			t.Fatal(err)
		}
		return false
	}
	worked, err := f.h.processNext(f.ctx)
	if err != nil || worked {
		t.Fatalf("started work after pause: %v %v", worked, err)
	}
}

func TestTidyCursorAtBoundary(t *testing.T) {
	f := newGalleryFixture(t)
	for i := range 3 {
		f.upload(string(rune('a'+i))+".png", solid(t, byte(i+1)), 201, nil)
	}
	if _, err := f.db.Exec("UPDATE photo_asset SET sharpness=1,visual_hash='abc'"); err != nil {
		t.Fatal(err)
	}
	var cursor string
	seen := map[string]bool{}
	for n := 0; n < 6; n++ {
		page, err := f.repo.Tidy(f.ctx, f.owner, f.library, cursor, 1)
		if err != nil || len(page.Groups) != 1 || len(page.Groups[0].Assets) != 1 {
			t.Fatalf("page %d: %+v %v", n, page, err)
		}
		g := page.Groups[0]
		key := g.Reason + g.Assets[0].ID
		if seen[key] || (n < 3) != (g.Reason == "similar") {
			t.Fatal("duplicate or misplaced", key)
		}
		seen[key] = true
		cursor = page.Next
		if (cursor == "") != (n == 5) {
			t.Fatalf("cursor ended at %d", n)
		}
	}
}

func TestDetectorMustReturnOneExplicitResult(t *testing.T) {
	for _, src := range []string{"{}", "null", `{"detections":null}`, `{"objects":[]}{}`, `{"objects":[]}` + strings.Repeat(" ", 256<<10)} {
		if _, _, err := readObjectLabels(strings.NewReader(src), Asset{}); err == nil {
			t.Errorf("accepted ambiguous result of %d bytes", len(src))
		}
	}
	for _, src := range []string{`{"objects":[]}`, `{"detections":[]}`} {
		if _, got, err := readObjectLabels(strings.NewReader(src), Asset{}); err != nil || len(got) != 0 {
			t.Fatal(got, err)
		}
	}
}
