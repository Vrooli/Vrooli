package prose

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	artifacts "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	"google.golang.org/protobuf/encoding/protojson"
)

type returnOwner struct {
	draft    *artifacts.DraftCurrentRevision
	requests []*artifacts.UpdateDraftBodyRequest
}

func (o *returnOwner) GetDraftCurrentRevision(context.Context, *connect.Request[artifacts.GetDraftCurrentRevisionRequest]) (*connect.Response[artifacts.GetDraftCurrentRevisionResponse], error) {
	return connect.NewResponse(&artifacts.GetDraftCurrentRevisionResponse{CurrentRevision: o.draft}), nil
}

func (o *returnOwner) UpdateDraftBody(_ context.Context, in *connect.Request[artifacts.UpdateDraftBodyRequest]) (*connect.Response[artifacts.UpdateDraftBodyResponse], error) {
	o.requests = append(o.requests, in.Msg)
	if len(o.requests) == 1 {
		return nil, errors.New("response lost")
	}
	if in.Msg.Guard.RevisionId != o.draft.RevisionId {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("changed"))
	}
	return connect.NewResponse(&artifacts.UpdateDraftBodyResponse{RevisionId: "returned", Draft: &artifacts.Draft{Id: o.draft.DraftId, Body: in.Msg.Body}}), nil
}

func TestDeskContentReturn(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	o := &returnOwner{draft: &artifacts.DraftCurrentRevision{DraftId: "post", RevisionId: "v1", Body: "Source", BodySha256: bodyDigest("Source"), HasStoredRevision: true}}
	s.contentDesk = func(context.Context) (contentClient, error) { return o, nil }
	_, err := s.PreviewContent(ctx, "wrong")
	require.ErrorIs(t, err, ErrReturnChanged)
	preview, err := s.PreviewContent(ctx, "post")
	require.NoError(t, err)
	o.draft.RevisionId = "v2"
	_, err = s.OpenContent(ctx, "post", preview.Target)
	require.ErrorIs(t, err, ErrReturnChanged)
	o.draft.RevisionId = "v1"
	p, err := s.OpenContent(ctx, "post", preview.Target)
	require.NoError(t, err)
	require.Equal(t, "Source", p.Text)
	again, err := s.OpenContent(ctx, "post", preview.Target)
	require.NoError(t, err)
	require.Equal(t, p.ID, again.ID)
	text := "Edited 🌊\n\n[Source](https://example.org)"
	secret := "Private data"
	_, err = s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: 1, Input: &DeskEdit{Text: &text, Title: &secret, Brief: &secret, Source: &secret, Voice: &secret}})
	require.NoError(t, err)
	_, err = s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: 2, Input: &DeskAnnotation{Text: secret}})
	require.NoError(t, err)
	approval := ReturnApproval{Target: preview.Target}
	_, err = s.ReturnPiece(ctx, p.ID, 3, approval)
	require.Error(t, err)
	approval.Consent = true
	_, err = s.ReturnPiece(ctx, p.ID, 2, approval)
	require.ErrorIs(t, err, ErrDeskStale)
	require.Empty(t, o.requests)
	_, err = s.ReturnPiece(ctx, p.ID, 3, approval)
	require.ErrorIs(t, err, errContentOffline)
	target, err := s.ReturnPiece(ctx, p.ID, 3, approval)
	require.NoError(t, err)
	require.Equal(t, "returned", target.BaseID)
	require.Len(t, o.requests, 2)
	require.Equal(t, o.requests[0].Guard.IdempotencyKey, o.requests[1].Guard.IdempotencyKey)
	require.Equal(t, text, o.requests[0].Body)
	require.Empty(t, o.requests[0].Id)
	require.NotContains(t, protojson.Format(o.requests[0]), secret)
	_, err = s.ReturnPiece(ctx, p.ID, 3, approval)
	require.NoError(t, err)
	require.Len(t, o.requests, 2)
	_, err = s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: 3, Input: &DeskEdit{Text: &secret}})
	require.NoError(t, err)
	_, err = s.ReturnPiece(ctx, p.ID, 4, ReturnApproval{Target: target, Consent: true})
	require.ErrorIs(t, err, ErrReturnChanged)
}

func TestDeskSectionReturn(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	_, err := service.db.Exec(`
 INSERT INTO prose_candidates VALUES('original',NULL,'{"id":"original","text":"Opening"}'),('ending',NULL,'{"id":"ending","text":"Ending"}');
 INSERT INTO prose_sections VALUES('a','doc','{"id":"a","document_id":"doc","position":1,"intent":"First","committed_candidate_id":"original"}'),('b','doc','{"id":"b","document_id":"doc","position":2,"intent":"Last","committed_candidate_id":"ending"}');
 INSERT INTO prose_documents VALUES('doc','{"id":"doc","section_ids":["a","b"],"title":"Original","status":"assembled","coherence":{"ok":true},"artifacts":["Keep this evidence"]}');`)
	require.NoError(t, err)
	require.NoError(t, s.projectLegacy(ctx))
	var id string
	require.NoError(t, service.db.QueryRow("SELECT piece_id FROM desk_origins WHERE source_id='a'").Scan(&id))
	_, err = service.db.Exec("DELETE FROM desk_destinations WHERE piece_id=?", id)
	require.NoError(t, err)
	d, err := s.Destination(ctx, id)
	require.NoError(t, err)
	text := "Edited\n\nSee [link](https://example.org)."
	note := "Private"
	_, err = s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 1, Input: &DeskEdit{Text: &text, Source: &note, Brief: &note}})
	require.NoError(t, err)
	next, err := s.ReturnPiece(ctx, id, 2, ReturnApproval{Target: d, Consent: true})
	require.NoError(t, err)
	require.NotEqual(t, d.BaseID, next.BaseID)
	doc, err := service.GetDocument(ctx, "doc")
	require.NoError(t, err)
	require.Equal(t, text+"\n\nEnding", doc.AssembledText)
	require.Equal(t, "draft", doc.Status)
	require.Nil(t, doc.Coherence)
	require.Equal(t, []string{"Keep this evidence"}, doc.Artifacts)
	require.Equal(t, next.BaseID, doc.Sections[0].CommittedCandidateID)
	var payload string
	require.NoError(t, service.db.QueryRow("SELECT payload FROM prose_candidates WHERE id=?", next.BaseID).Scan(&payload))
	require.False(t, strings.Contains(payload, note))
	require.NoError(t, service.db.QueryRow("SELECT payload FROM prose_candidates WHERE id='original'").Scan(&payload))
	require.Contains(t, payload, "Opening")
	require.NoError(t, s.projectLegacy(ctx))
	_, err = service.db.Exec(`UPDATE prose_sections SET payload=json_set(payload,'$.committed_candidate_id','original') WHERE id='a'`)
	require.NoError(t, err)
	_, err = s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 3, Input: &DeskEdit{Text: &note}})
	require.NoError(t, err)
	_, err = s.ReturnPiece(ctx, id, 4, ReturnApproval{Target: next, Consent: true})
	require.ErrorIs(t, err, ErrReturnChanged)
}
