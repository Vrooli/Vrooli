//go:build audio_lab

package corpus_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/corpus"
	"audio-tools/internal/corpus/corpustest"
	"audio-tools/internal/testutil/mocks"

	"github.com/vrooli/api-core/scheduletest"
)

func newService(t *testing.T) (*corpus.Service, *mocks.FakeBlobStore) {
	t.Helper()
	clk := scheduletest.New(time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC))
	repo := corpus.NewSQLiteRepository(newSchemaDB(t), clk)
	blobs := mocks.NewFakeBlobStore()
	return corpus.NewService(repo, blobs, clk), blobs
}

func TestService_CreateGetAudioDelete(t *testing.T) {
	ctx := context.Background()
	svc, blobs := newService(t)

	audio := make([]byte, 10_240)
	copy(audio, []byte{1, 2, 3, 4, 5, 6})
	clip, err := svc.CreateClip(ctx, corpus.CreateClipInput{
		Audio:            audio,
		ReferenceText:    "hello world",
		Tags:             []string{"smoke"},
		DurationMs:       320,
		SampleRateHz:     16000,
		Format:           "pcm_s16le",
		Source:           corpus.SourceFreeForm,
		CorpusRevision:   "voice-pilot-en-v1",
		LicenseReference: "fixture-license-1",
		SpeakerPseudonym: "speaker-01",
		Split:            corpus.SplitHeldOut,
		NoiseCondition:   corpus.NoiseNoisy,
		SNRDB:            20,
	})
	require.NoError(t, err)
	require.NotEmpty(t, clip.BlobKey)
	require.Contains(t, clip.BlobKey, "clips/2026-06/", "blob key is the dated hierarchical scheme")
	require.Equal(t, 1, blobs.Count(), "audio bytes landed in the blob store")

	gotAudio, gotClip, err := svc.GetClipAudio(ctx, clip.ID)
	require.NoError(t, err)
	require.Equal(t, audio, gotAudio, "audio round-trips byte-for-byte")
	require.EqualValues(t, 320, gotClip.DurationMs)
	require.Equal(t, "hello world", gotClip.ReferenceText)
	require.Equal(t, "voice-pilot-en-v1", gotClip.CorpusRevision)
	require.Equal(t, "fixture-license-1", gotClip.LicenseReference)
	require.Equal(t, "speaker-01", gotClip.SpeakerPseudonym)
	require.Equal(t, corpus.SplitHeldOut, gotClip.Split)
	require.Equal(t, corpus.NoiseNoisy, gotClip.NoiseCondition)
	require.Equal(t, float64(20), gotClip.SNRDB)
	require.Len(t, gotClip.ContentSHA256, 64, "stored clip must carry a content digest")

	require.NoError(t, svc.DeleteClip(ctx, clip.ID))
	require.Equal(t, 0, blobs.Count(), "delete removes the blob too")
	_, err = svc.GetClip(ctx, clip.ID)
	require.ErrorAs(t, err, &corpus.ErrClipNotFound{})
}

func TestService_CreateRequiresAudio(t *testing.T) {
	db := newSchemaDB(t)
	clk := scheduletest.New(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC))
	svc := corpus.NewService(corpus.NewSQLiteRepository(db, clk), mocks.NewFakeBlobStore(), clk)
	_, err := svc.CreateClip(context.Background(), corpus.CreateClipInput{ReferenceText: "no audio"})
	require.Error(t, err)
}

func TestService_PCMClockKeepsDeclaredRateAndAnExactSubMillisecondBound(t *testing.T) {
	ctx := context.Background()
	svc, blobs := newService(t)
	short := corpus.CreateClipInput{
		Audio: []byte{1, 2}, Format: "pcm", DurationMs: 5_000, ReferenceText: "sample",
		TimedReference: &corpus.TimedReference{
			Words:      []corpus.TimedWord{{Word: "sample", EndSeconds: 1.0 / 16_000}},
			Provenance: corpus.TimingProvenance{Status: "draft", SourceReference: "fixture"},
		},
	}
	clip, err := svc.CreateClip(ctx, short)
	require.NoError(t, err)
	require.EqualValues(t, 0, clip.DurationMs)
	require.Equal(t, 16_000, clip.SampleRateHz)
	require.Equal(t, "pcm", clip.Format)
	short.TimedReference.Words[0].EndSeconds = 2.0 / 16_000
	_, err = svc.CreateClip(ctx, short)
	require.ErrorIs(t, err, corpus.ErrInvalidClipInput)
	require.ErrorContains(t, err, "exceeds clip duration")

	_, err = svc.CreateClip(ctx, corpus.CreateClipInput{Audio: []byte{1, 2}, Format: "pcm_s16le", SampleRateHz: -1})
	require.ErrorIs(t, err, corpus.ErrInvalidClipInput)
	require.Equal(t, 1, blobs.Count(), "invalid input never stores a blob")
	clip, err = svc.CreateClip(ctx, corpus.CreateClipInput{Audio: make([]byte, 24_028), Format: "pcm_s16le", SampleRateHz: 24_000})
	require.NoError(t, err)
	require.Equal(t, 24_000, clip.SampleRateHz)
	require.EqualValues(t, 501, clip.DurationMs)
}

func TestService_ReadingLegacyPCMDoesNotRewriteTheStoredMetadata(t *testing.T) {
	ctx := context.Background()
	clk := scheduletest.New(time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC))
	repo := corpus.NewSQLiteRepository(newSchemaDB(t), clk)
	blobs := mocks.NewFakeBlobStore()
	legacy := corpus.Clip{BlobKey: "legacy", Format: "pcm_s16le", DurationMs: 10_000, Tags: []string{}}
	legacy, err := repo.Create(ctx, legacy)
	require.NoError(t, err)
	audio := []byte{1, 2, 3}
	require.NoError(t, blobs.Put(ctx, legacy.BlobKey, audio, "audio/L16"))
	got, metadata, err := corpus.NewService(repo, blobs, clk).GetClipAudio(ctx, legacy.ID)
	require.NoError(t, err)
	require.Equal(t, audio, got)
	require.Equal(t, legacy, metadata)
}

func TestService_ReviewReferenceBindsExactSavedTranscriptAndRejectsStaleDigest(t *testing.T) {
	ctx := corpustest.ReviewerContext(context.Background())
	svc, _ := newService(t)
	clip, err := svc.CreateClip(ctx, corpus.CreateClipInput{Audio: []byte{1, 2}, ReferenceText: "old words", Format: "pcm_s16le"})
	require.NoError(t, err)
	_, err = svc.ReviewReference(ctx, clip.ID, corpus.ReferenceDigest("stale"), "corrected words", "reviewer-1", "listen-v1")
	require.ErrorAs(t, err, &corpus.ErrStaleReference{})
	unchanged, err := svc.GetClip(ctx, clip.ID)
	require.NoError(t, err)
	require.Equal(t, "old words", unchanged.ReferenceText)
	require.Nil(t, unchanged.ReferenceReview)

	saved, err := svc.ReviewReference(ctx, clip.ID, corpus.ReferenceDigest("old words"), "corrected words", "reviewer-1", "listen-v1")
	require.NoError(t, err)
	require.Equal(t, "corrected words", saved.ReferenceText)
	require.NotNil(t, saved.ReferenceReview)
	require.Equal(t, corpus.ReferenceDigest(saved.ReferenceText), saved.ReferenceReview.ReferenceSHA256)
	require.Equal(t, "reviewer-1", saved.ReferenceReview.Reviewer)
	require.Equal(t, "listen-v1", saved.ReferenceReview.Protocol)
	require.NotEmpty(t, saved.ReferenceReview.ReviewedAt)
	require.NotNil(t, saved.ReferenceReview.Authority)
}

func TestService_ReviewAttributionBindsExactTimedWordsAndRejectsStaleForms(t *testing.T) {
	ctx := corpustest.ReviewerContext(context.Background())
	db := newSchemaDB(t)
	clk := scheduletest.New(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC))
	svc := corpus.NewService(corpus.NewSQLiteRepository(db, clk), mocks.NewFakeBlobStore(), clk)
	reference := &corpus.TimedReference{
		Words: []corpus.TimedWord{
			{Word: "hello", StartSeconds: 0.1, EndSeconds: 0.4, SpeakerID: "speaker-a"},
			{Word: "world", StartSeconds: 0.3, EndSeconds: 0.7, SpeakerID: "speaker-b"},
		},
		Provenance: corpus.TimingProvenance{Status: "human_reviewed", SourceReference: "import-claim", Reviewer: "claimed-reviewer", ReviewMethod: "claimed-listen", ReviewedAt: "2026-11-20T22:00:00Z"},
	}
	clip, err := svc.CreateClip(ctx, corpus.CreateClipInput{Audio: make([]byte, 32_000), ReferenceText: "hello world", Format: "pcm_s16le", SampleRateHz: 16000, TimedReference: reference})
	require.NoError(t, err)
	digest, err := corpus.TimedReferenceDigest(clip.TimedReference)
	require.NoError(t, err)
	_, err = svc.ReviewAttribution(ctx, clip.ID, corpus.ReferenceDigest("stale"), "listen-with-speaker-map-v1")
	require.ErrorAs(t, err, &corpus.ErrStaleTimedReference{})

	saved, err := svc.ReviewAttribution(ctx, clip.ID, digest, "listen-with-speaker-map-v1")
	require.NoError(t, err)
	require.NotNil(t, saved.AttributionReview)
	require.Equal(t, digest, saved.AttributionReview.TimedReferenceSHA256)
	require.Equal(t, "authenticated human", saved.AttributionReview.Reviewer)
	require.NotEmpty(t, saved.AttributionReview.ReviewedAt)
	require.True(t, saved.AttributionReview.HasOwnerAuthority())
	require.NoError(t, saved.AttributionReview.ValidateFor(saved))

	// The receipt survives a reload, then fails closed if a persisted word
	// label or interval is tampered with after the review.
	reloaded, err := svc.GetClip(ctx, clip.ID)
	require.NoError(t, err)
	require.NotNil(t, reloaded.AttributionReview)
	changed := *reloaded.TimedReference
	changed.Words = append([]corpus.TimedWord(nil), reloaded.TimedReference.Words...)
	changed.Words[0].SpeakerID = "speaker-c"
	encoded, err := json.Marshal(&changed)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE corpus_timed_references SET annotation_json = ? WHERE clip_id = ?`, string(encoded), clip.ID)
	require.NoError(t, err)
	tampered, err := svc.GetClip(ctx, clip.ID)
	require.NoError(t, err)
	require.ErrorContains(t, tampered.AttributionReview.ValidateFor(tampered), "stale")
}

func TestTimedReferenceDigestBindsSpeakerBoundsAndOverlaps(t *testing.T) {
	base := &corpus.TimedReference{Words: []corpus.TimedWord{
		{Word: "hello", StartSeconds: .1, EndSeconds: .4, SpeakerID: "a"},
		{Word: "there", StartSeconds: .3, EndSeconds: .6, SpeakerID: "b"},
	}}
	digest, err := corpus.TimedReferenceDigest(base)
	require.NoError(t, err)
	mutations := []func(*corpus.TimedReference){
		func(r *corpus.TimedReference) { r.Words[0].Word = "hullo" },
		func(r *corpus.TimedReference) { r.Words[0].StartSeconds = .11 },
		func(r *corpus.TimedReference) { r.Words[0].EndSeconds = .41 },
		func(r *corpus.TimedReference) { r.Words[0].SpeakerID = "b" },
		func(r *corpus.TimedReference) { r.Words[1].StartSeconds = .5 },
	}
	for _, mutate := range mutations {
		copy := *base
		copy.Words = append([]corpus.TimedWord(nil), base.Words...)
		mutate(&copy)
		got, digestErr := corpus.TimedReferenceDigest(&copy)
		require.NoError(t, digestErr)
		require.NotEqual(t, digest, got)
	}
}

func TestService_ReviewedClipRejectsSubstitutedAudio(t *testing.T) {
	ctx := corpustest.ReviewerContext(context.Background())
	svc, blobs := newService(t)
	clip, err := svc.CreateClip(ctx, corpus.CreateClipInput{Audio: []byte{1, 2}, ReferenceText: "original words", Format: "pcm_s16le"})
	require.NoError(t, err)
	_, err = svc.ReviewReference(ctx, clip.ID, corpus.ReferenceDigest(clip.ReferenceText), clip.ReferenceText, "reviewer", "listen-v1")
	require.NoError(t, err)
	audio, _, err := svc.GetClipAudio(ctx, clip.ID)
	require.NoError(t, err)
	require.Equal(t, []byte{1, 2}, audio)
	require.NoError(t, blobs.Put(ctx, clip.BlobKey, []byte{3, 4}, "audio/pcm"))
	audio, _, err = svc.GetClipAudio(ctx, clip.ID)
	require.ErrorContains(t, err, "does not match its stored digest")
	require.Empty(t, audio)
}

func makeReviewGroup(t *testing.T, alter func(index int, in *corpus.CreateClipInput), lineageAlter func(index int, entry *corpus.LineageEntry)) (*corpus.Service, []corpus.Clip) {
	t.Helper()
	clk := scheduletest.New(time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC))
	repo := corpus.NewSQLiteRepository(newSchemaDB(t), clk)
	svc := corpus.NewService(repo, mocks.NewFakeBlobStore(), clk)
	text := "the source transcript"
	clips := make([]corpus.Clip, 0, 3)
	for i, condition := range []corpus.NoiseCondition{corpus.NoiseClean, corpus.NoiseNoisy, corpus.NoiseNoisy} {
		in := corpus.CreateClipInput{ReferenceText: text, CorpusRevision: "vctk-v1", SpeakerPseudonym: "vctk-p230", LicenseReference: "license", Split: corpus.SplitHeldOut, NoiseCondition: condition}
		if i == 2 {
			in.SNRDB = 10
		} else if i == 1 {
			in.SNRDB = 20
		}
		if alter != nil {
			alter(i, &in)
		}
		entry := corpus.LineageEntry{SourceID: "p230_001", SpeakerPseudonym: in.SpeakerPseudonym, AccentGroup: "uk"}
		if lineageAlter != nil {
			lineageAlter(i, &entry)
		}
		id := []string{"variant-0", "variant-1", "variant-2"}[i]
		clip, err := repo.Create(context.Background(), corpus.Clip{ID: id, ReferenceText: in.ReferenceText, BlobKey: id, CorpusRevision: in.CorpusRevision, SpeakerPseudonym: entry.SpeakerPseudonym, LicenseReference: in.LicenseReference, Split: in.Split, NoiseCondition: condition, SourceID: entry.SourceID, AccentGroup: entry.AccentGroup, ManifestTranscriptSHA256: corpus.ReferenceDigest(in.ReferenceText), LineageManifestSHA256: strings.Repeat("f", 64)})
		require.NoError(t, err)
		clips = append(clips, clip)
	}
	return svc, clips
}

func reviewGroupMembers(clips []corpus.Clip) []corpus.ReviewMember {
	members := make([]corpus.ReviewMember, 0, len(clips))
	for _, clip := range clips {
		members = append(members, corpus.ReviewMember{ID: clip.ID, ExpectedReferenceSHA256: corpus.ReferenceDigest(clip.ReferenceText)})
	}
	return members
}

func TestService_ReviewReferenceGroupAuditsEveryExactVariant(t *testing.T) {
	svc, clips := makeReviewGroup(t, nil, nil)
	saved, err := svc.ReviewReferenceGroup(corpustest.ReviewerContext(context.Background()), reviewGroupMembers(clips), "corrected source transcript", "human-1", "listen-and-correct-each-source-variant-v1")
	require.NoError(t, err)
	require.Len(t, saved, 3)
	groupID := saved[0].ReferenceReview.ReviewGroupID
	require.NotEmpty(t, groupID)
	for _, clip := range saved {
		require.Equal(t, "corrected source transcript", clip.ReferenceText)
		require.NotNil(t, clip.ReferenceReview)
		require.Equal(t, corpus.ReferenceDigest(clip.ReferenceText), clip.ReferenceReview.ReferenceSHA256)
		require.Equal(t, "listen-and-correct-each-source-variant-v1", clip.ReferenceReview.Protocol)
		require.Equal(t, groupID, clip.ReferenceReview.ReviewGroupID)
		require.NotNil(t, clip.ReferenceReview.Authority)
	}
	require.NotEqual(t, saved[0].ReferenceReview.Authority, saved[1].ReferenceReview.Authority)
}

func TestService_ReviewReferenceGroupRejectsUnsafeScopesAndStaleMembers(t *testing.T) {
	tests := []struct {
		name         string
		alter        func(int, *corpus.CreateClipInput)
		lineageAlter func(int, *corpus.LineageEntry)
		mutate       func([]corpus.ReviewMember)
		want         string
	}{
		{name: "revision mismatch", alter: func(i int, in *corpus.CreateClipInput) {
			if i == 2 {
				in.CorpusRevision = "other"
			}
		}, want: "mismatched revision"},
		{name: "speaker mismatch", alter: func(i int, in *corpus.CreateClipInput) {
			if i == 2 {
				in.SpeakerPseudonym = "other"
			}
		}, want: "mismatched revision"},
		{name: "accent mismatch", lineageAlter: func(i int, entry *corpus.LineageEntry) {
			if i == 2 {
				entry.AccentGroup = "us"
			}
		}, want: "mismatched revision"},
		{name: "source mismatch", lineageAlter: func(i int, entry *corpus.LineageEntry) {
			if i == 2 {
				entry.SourceID = "other-source"
			}
		}, want: "missing clip"},
		{name: "transcript mismatch", alter: func(i int, in *corpus.CreateClipInput) {
			if i == 2 {
				in.ReferenceText = "a different transcript"
			}
		}, want: "mismatched transcripts"},
		{name: "stale digest", mutate: func(m []corpus.ReviewMember) { m[1].ExpectedReferenceSHA256 = corpus.ReferenceDigest("stale") }, want: "changed since review began"},
		{name: "partial group", want: "every source variant"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, clips := makeReviewGroup(t, tt.alter, tt.lineageAlter)
			members := reviewGroupMembers(clips)
			if tt.mutate != nil {
				tt.mutate(members)
			}
			if tt.name == "partial group" {
				members = members[:2]
			}
			_, err := svc.ReviewReferenceGroup(corpustest.ReviewerContext(context.Background()), members, "corrected", "human-1", "listen-each-v1")
			require.ErrorContains(t, err, tt.want)
			for _, before := range clips {
				after, getErr := svc.GetClip(context.Background(), before.ID)
				require.NoError(t, getErr)
				require.Equal(t, before.ReferenceText, after.ReferenceText)
				require.Nil(t, after.ReferenceReview)
			}
		})
	}
}

// failingRepo errors on Create so the service's blob-rollback can be tested.
type failingRepo struct{ corpus.Repository }

func (failingRepo) Create(context.Context, corpus.Clip) (corpus.Clip, error) {
	return corpus.Clip{}, errors.New("metadata write failed")
}

func TestService_RollsBackBlobOnMetadataFailure(t *testing.T) {
	clk := scheduletest.New(time.Date(2026, 6, 29, 12, 0, 0, 0, time.UTC))
	blobs := mocks.NewFakeBlobStore()
	svc := corpus.NewService(failingRepo{}, blobs, clk)

	_, err := svc.CreateClip(context.Background(), corpus.CreateClipInput{
		Audio: []byte{1, 2}, ReferenceText: "x", Format: "pcm_s16le",
	})
	require.ErrorContains(t, err, "metadata write failed")
	require.Equal(t, 0, blobs.Count(), "a failed metadata write must not leak an orphan blob")
}
