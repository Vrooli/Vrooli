package hub

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvidenceReviewRestatingCountsRenderedEvidence(t *testing.T) {
	var poster bytes.Buffer
	require.NoError(t, jpeg.Encode(&poster, image.NewRGBA(image.Rect(0, 0, 3, 3)), nil))
	preview := map[string]any{"src": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(poster.Bytes())}
	review := map[string]any{
		"title": "Village road film", "prompt": "How well does this revision work?", "version": "graphics-v2",
		"context": "Compare the tile changes at 0:20 and 0:35, then listen for the new closing line.", "preview": preview,
	}
	spec := AskSpec{Question: "How well does this revision work?", TemplateName: "evidence-decision",
		TemplateData: map[string]any{"review": review}}
	reading, recognized := evidenceReviewReading(spec)
	require.True(t, recognized)
	require.Equal(t, 1, reading.media)
	require.False(t, reading.restates())
	explainer := PacketExplainer{HTML: []byte("<!doctype html><html><body><main></main></body></html>"), Size: 60}
	for _, warning := range CheckPacket(spec, nil, &explainer) {
		require.NotEqual(t, WarnPageNoPicture, warning.Code)
	}

	preview["src"] = "data:image/jpeg;base64,aGVsbG8="
	reading, _ = evidenceReviewReading(spec)
	require.Zero(t, reading.media)
	require.True(t, reading.restates())

	delete(review, "preview")
	review["post"] = map[string]any{"channel": "Reddit", "body": "An exact community post the operator can read."}
	reading, _ = evidenceReviewReading(spec)
	require.Equal(t, 1, reading.media)
	for _, warning := range CheckPacket(spec, nil, &explainer) {
		require.NotEqual(t, WarnPageNoPicture, warning.Code)
	}
	stored := AskRecord{Question: spec.Question, TemplateName: spec.TemplateName, TemplateData: spec.TemplateData}
	fromStored := specFromAsk(stored, nil)
	require.Equal(t, spec.TemplateName, fromStored.TemplateName)
	require.Equal(t, spec.TemplateData, fromStored.TemplateData)
	rehydrated, _ := evidenceReviewReading(fromStored)
	require.Equal(t, reading, rehydrated)
}

func TestComparisonEvidenceUsesTheTwoSealedFolderEntries(t *testing.T) {
	spec := AskSpec{Question: "Which edit is clearer?", TemplateName: "evidence-decision",
		TemplateData: map[string]any{
			"comparison": map[string]any{"question": "Which edit is clearer?"},
			"record": map[string]any{"sides": map[string]any{
				"a": map[string]any{"label": "Mars first", "src": "clips/mars.mp4"},
				"b": map[string]any{"label": "Room first", "src": "clips/room.mp4"},
			}},
		}, Attachments: []AskAttachment{{Name: "clips", Entries: []AskAttachmentEntry{{Path: "mars.mp4"}, {Path: "room.mp4"}}}}}
	reading, recognized := evidenceReviewReading(spec)
	require.True(t, recognized)
	require.Equal(t, 2, reading.media)
	spec.Attachments = nil
	reading, _ = evidenceReviewReading(spec)
	require.Zero(t, reading.media)
	require.True(t, reading.restates())
}
