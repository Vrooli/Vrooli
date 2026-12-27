package safety

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	dbtest "github.com/vrooli/api-core/databasetest"

	"image-tools/internal/access"
	"image-tools/internal/storage"
)

// Each test owns its schema and staging hooks. A grey rectangle is
// sufficient to exercise the actual encoders and content addresses.
func testDecisions(t *testing.T) (*Decisions, []byte) {
	t.Helper()
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	d := &Decisions{DB: dbtest.NewSQLite(t), Blobs: store, Gate: NewGate(TierLocal)}
	_, err := d.DB.ExecContext(t.Context(), Schema())
	require.NoError(t, err)
	d.Gate.SetMinorReviewer(cleanReviewer{})
	store.BeforeWrite, store.BeforeRead = d.BeginBlob, d.ReadBlob
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 4))))
	return d, b.Bytes()
}

func TestReleaseInheritsNewPrivacyAndInstalledWeights(t *testing.T) {
	d, raw := testDecisions(t)
	ctx := t.Context()
	source := append(slices.Clone(raw), "camera"...)
	require.NoError(t, d.Blobs.Put(ctx, "in/source", bytes.NewReader(source), "image/png"))
	original := taken()
	d.PhotoFactsByHash = func(_ context.Context, _ string, hash string) (map[string]string, error) {
		if hash == digest(source) {
			return original, nil
		}
		return nil, nil
	}
	var installed string
	d.ModelFacts = func(context.Context, string) (Artifact, error) {
		return Artifact{Run: "yes", Sell: "yes", Host: "yes", InstalledHash: func(context.Context) (string, error) { return installed, nil }}, nil
	}
	d.AdapterFacts = func(context.Context, string) (Artifact, error) {
		return Artifact{Hash: digest([]byte("style")), Sell: "no"}, nil
	}
	payload := []byte(`{"model_id":"test","input_ref":"in/source","adapters":[{"id":"style","weight":"high"}],"consent_affirmed":true}`)
	run, err := d.BeginJob(ctx, "queued", "text_to_image", payload)
	require.NoError(t, err)
	require.True(t, d.Started(run, "queued", "text_to_image"))
	installed = digest([]byte("installed after admission"))
	original["picture.private"] = "yes"
	const key = "out/variant.png"
	for _, ref := range []string{key, "out/intermediate.png"} {
		require.NoError(t, d.Blobs.Put(run, ref, bytes.NewReader(raw), "image/png"))
		require.Error(t, d.ReadBlob(ctx, ref), "visible before release")
	}
	meta, err := d.FinishJob(run, key, nil)
	require.NoError(t, err)
	require.Equal(t, "true", meta["private"])
	require.NotEmpty(t, meta["decision_id"])
	require.NoError(t, d.DiscardPending(run))
	_, err = d.read(run, "out/intermediate.png")
	require.Error(t, err, "unused variation survived cleanup")
	require.ErrorIs(t, d.ReadBlob(access.WithGuest(ctx), key), access.ErrPermissionDenied)

	request := SendRequest{Ref: key, Use: Use{OK: []string{"likeness", "terms"}}}
	preview, body, _, err := d.Send(ctx, request, true)
	require.NoError(t, err)
	require.Empty(t, body)
	require.Equal(t, "no", preview.Origin.Sell)
	require.Contains(t, preview.Origin.Models, installed)
	for _, format := range []string{"png", "jpeg", "webp"} {
		request.Format, request.Width = format, 4
		sent, data, _, err := d.Send(ctx, request, false)
		require.NoError(t, err, format)
		require.Equal(t, "allow", sent.Verdict)
		require.NotEqual(t, preview.ID, sent.ID)
		require.Contains(t, string(data), markName)
		facts, err := d.Lookup(ctx, digest(data))
		require.NoError(t, err)
		require.Equal(t, "yes", facts["picture.private"])
		require.Equal(t, "no", ImportFacts(data, facts)["source.sell"])
		require.Equal(t, "ask", ImportFacts(data, nil)["model.sell"], "an external mark cannot grant rights")
	}
	require.NoError(t, d.SaveSettings(ctx, Settings{Away: "ask", Sell: true}, ""))
	denied, data, _, err := d.Send(ctx, request, false)
	require.NoError(t, err)
	require.Equal(t, "refuse", denied.Verdict)
	require.Nil(t, data, "a previous preview cannot authorize a new use")
}

func TestAgreementOnDuplicateSourceDoesNotTransfer(t *testing.T) {
	d, raw := testDecisions(t)
	ctx := t.Context()
	_, err := d.DB.ExecContext(ctx, `CREATE TABLE photo_asset_subject(asset_id TEXT, subject_id TEXT, PRIMARY KEY(asset_id,subject_id));
    INSERT INTO photo_asset_subject VALUES('one','subject'),('two','subject');`)
	require.NoError(t, err)
	hash := digest(raw)
	d.SubjectLinked = func(context.Context, string, string, string) (bool, error) { return true, nil }
	d.PhotoFacts = func(context.Context, string, string) (string, map[string]string, error) {
		return "library/" + hash[:2] + "/" + hash, taken(), nil
	}
	d.PeopleByHash = func(_ context.Context, _ string, h string) (map[string][]string, error) {
		if h != hash {
			return nil, nil
		}
		return map[string][]string{"one": {"subject"}, "two": {"subject"}}, nil
	}
	note := Agreement{SubjectID: "subject", Scope: "likeness"}
	for _, id := range []string{"one", "two"} {
		note.AssetID = id
		require.NoError(t, d.UpdateAgreement(ctx, note, false))
		f, _, err := d.picture(ctx, hash, taken(), raw)
		require.NoError(t, err)
		require.Equal(t, yes(id == "two"), f["person.agreed"])
		require.Equal(t, "no", f["person.agreed_sexual"])
	}
	notes, err := d.Agreements(ctx, "one")
	require.NoError(t, err)
	require.Len(t, notes, 1)
	preview, _, _, err := d.Send(ctx, SendRequest{Ref: "library:one"}, true)
	require.NoError(t, err)
	require.Equal(t, "allow", preview.Verdict)
	run, err := BeginEdit(WithDecisions(ctx, d), "crop", raw)
	require.NoError(t, err)
	require.NoError(t, d.UpdateAgreement(ctx, note, true))
	kept, id, err := FinishEdit(run, append(slices.Clone(raw), "change"...))
	require.NoError(t, err)
	require.NotEmpty(t, ResultMeta(run, kept, id)["decision_id"])
	f, _, err := d.picture(ctx, digest(kept), taken(), kept)
	require.NoError(t, err)
	require.Equal(t, "no", f["person.agreed"], "copied note survived withdrawal")
	require.ErrorIs(t, d.UpdateAgreement(access.WithGuest(ctx), note, false), access.ErrPermissionDenied)
	app := access.WithCaller(ctx, access.Actor{Kind: "app"})
	require.Error(t, d.ReadBlob(app, "out/legacy.png"))
	require.NoError(t, d.ReadBlob(app, "out/"+digest(kept)+".png"))
	require.Error(t, d.ReadBlob(access.WithOwner(app, "other"), "out/"+digest(kept)+".png"))
}

func TestProfileAndReviewHealthAfterRetry(t *testing.T) {
	for _, key := range []string{ReviewModeEnv, ReviewProfileNameEnv, ReviewProfileEnv, ReviewQuarantineHoursEnv, "IMAGE_TOOLS_DEPLOYMENT_TIER"} {
		t.Setenv(key, "")
	}
	t.Setenv("VROOLI_AUTH_MODE", "local_multi_user")
	p, err := ResolvePolicyChecked()
	require.NoError(t, err)
	require.Equal(t, TierPublic, p.Tier)
	require.True(t, p.ForceNSFWScan)
	t.Setenv(ReviewModeEnv, "shadow")
	_, err = ResolvePolicyChecked()
	require.Error(t, err)
	r, err := NewCommandReviewerWithProfile("synthetic", p.ReviewProfile)
	require.NoError(t, err)
	g := NewGateFromPolicy(p)
	g.SetMinorReviewer(NewSecondOpinionReviewerWithProfile(r, &fixedJudge{}, SecondOpinionProfile{Enabled: true}))
	for i, reply := range []string{`null`, `{"action":"allow"}`} {
		_, err := r.reviewWith(t.Context(), [][]byte{{1}}, func(context.Context, []byte) ([]byte, string, error) { return []byte(reply), "", nil })
		h := g.ReviewerHealth()
		require.Equal(t, i == 1, err == nil)
		require.Equal(t, err == nil, h.Available)
		require.EqualValues(t, 1, h.Errors)
		require.EqualValues(t, i+1, h.Reviews)
	}
	require.Contains(t, g.Summary(), "2 reviews")
}

func TestFrameChecksRememberTheStrictestObservationAcrossBatches(t *testing.T) {
	d, raw := testDecisions(t)
	run, err := d.BeginJob(t.Context(), "clip", "video_edit", nil)
	require.NoError(t, err)
	// Two batches, one synthetic score in the first batch's uncertain band.
	findings := make([]MinorImageFinding, 8)
	findings[0].Scores = map[string]float64{"falconsai-nsfw": 0.11, "adamcodd-vit-nsfw": 0}
	d.Gate.SetMinorReviewer(fixedReviewer{MinorVerdict{Images: findings}})
	frames := func(visit func([]byte) error) error {
		for range 8 {
			if err := visit(raw); err != nil {
				return err
			}
		}
		return nil
	}
	_, err = d.Gate.ReviewClip(run, "video_edit", frames)
	require.NoError(t, err)
	require.Nil(t, current(run).frames, "the source cannot authorize output frames")
	_, err = d.Gate.ReviewClip(OutputFrames(run), "video_edit", frames)
	require.NoError(t, err)
	d.Gate.SetMinorReviewer(cleanReviewer{})
	_, err = d.Gate.ReviewClip(OutputFrames(run), "video_edit", frames)
	require.NoError(t, err)
	require.Equal(t, "maybe", current(run).frames["picture.sexual"])
	require.True(t, ShowCover(current(run).frames))
}
