package conversations_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
)

// A scenario that sends as itself (a "<source>-notification-hub" principal) is a
// verified sender, so it can carry a whole decision packet: it stores the files,
// asks with them attached, and closes its own ask. An identityless host process
// can also upload packet bytes, and a sender cannot touch another source's ask.

const explainerPage = "<!doctype html><title>Compare</title><h1>Two options</h1>"

func (f *readerFixture) putAs(t *testing.T, who, content string) string {
	t.Helper()
	hash := hashOf([]byte(content))
	_, err := f.client.PutAttachmentBlob(context.Background(), reading(who, &v1.PutAttachmentBlobRequest{Sha256: hash, MediaType: "text/html", Content: []byte(content)}))
	require.NoError(t, err)
	return hash
}

func TestAServiceSenderCarriesAFullPacketWithAnExplainer(t *testing.T) {
	ctx := context.Background()
	f := newReaderFixture(t)
	const sender = "bearer:snd-desk"

	stat, err := f.client.StatAttachmentBlobs(ctx, reading(sender, &v1.StatAttachmentBlobsRequest{Sha256: []string{hashOf([]byte(explainerPage))}}))
	require.NoError(t, err)
	require.Len(t, stat.Msg.GetMissing(), 1, "the Hub does not hold the page yet")
	hash := f.putAs(t, sender, explainerPage)

	response, err := f.client.Ask(ctx, reading(sender, &v1.AskRequest{
		Question: "Which option?", AllowedAnswers: []string{"a", "b"}, SensitivityLabel: "private", IdempotencyKey: "desk-packet",
		Deadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		Attachments: []*v1.AskAttachment{
			{Name: "compare.html", Label: "Compare the options", Kind: v1.AskAttachment_KIND_FILE, Role: v1.AskAttachment_ROLE_EXPLAINER, Sha256: hash},
		},
	}))
	require.NoError(t, err)
	for _, warning := range response.Msg.GetWarnings() {
		require.NotEqual(t, "dropped", warning.GetSeverity(), "a verified sender's packet is kept: %v", warning)
	}

	got, err := f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: response.Msg.GetAskId()}))
	require.NoError(t, err)
	require.Equal(t, "research-desk", got.Msg.GetAsk().GetSource())
	require.Len(t, got.Msg.GetAsk().GetAttachments(), 1)
	require.Equal(t, v1.AskAttachment_ROLE_EXPLAINER, got.Msg.GetAsk().GetAttachments()[0].GetRole())

	// The sender reads back what it sent, packet included.
	back, err := f.client.GetAsk(ctx, reading(sender, &v1.GetAskRequest{AskId: response.Msg.GetAskId()}))
	require.NoError(t, err)
	require.Equal(t, response.Msg.GetAskId(), back.Msg.GetAsk().GetId())
}

func TestStoringAFileDoesNotNeedIdentityButInventoryReadsDo(t *testing.T) {
	ctx := context.Background()
	f := newReaderFixture(t)
	put := &v1.PutAttachmentBlobRequest{Sha256: hashOf([]byte(explainerPage)), Content: []byte(explainerPage)}

	for _, who := range []string{
		"", "bearer:nothing", "bearer:snd-no-scope", "bearer:snd-wrong-aud",
		"bearer:svc-desk", "bearer:snd-desk", "owner", "run:valid-r1+c=conv-1",
		"run:not-a-verified-run-tok",
	} {
		_, err := f.client.PutAttachmentBlob(ctx, reading(who, put))
		require.NoError(t, err, who)
	}
	_, err := f.client.StatAttachmentBlobs(ctx, reading("", &v1.StatAttachmentBlobsRequest{Sha256: []string{put.GetSha256()}}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "anonymous callers can upload but cannot inspect shared inventory")
}

func TestWithdrawByExactIDNeedsNoIdentity(t *testing.T) {
	ctx := context.Background()
	f := newReaderFixture(t)
	direct := f.ask(t, "bearer:snd-treasury", "direct")
	event := f.eventAsk(t, "research-desk", "event")

	for _, id := range []string{direct, event} {
		for range 2 {
			closed, err := f.client.Withdraw(ctx, reading("", withdrawal(id, "")))
			require.NoError(t, err)
			require.Equal(t, "withdrawn", closed.Msg.GetState())
		}
	}

	answered := f.ask(t, "bearer:snd-desk", "already answered")
	ask, err := f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: answered}))
	require.NoError(t, err)
	option := ask.Msg.GetAsk().GetOptions()[0].GetKey()
	answer := &v1.AnswerRequest{AskId: answered, Answer: option}
	_, err = f.client.Answer(ctx, reading("", answer))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = f.client.Answer(ctx, reading("owner", answer))
	require.NoError(t, err)
	_, err = f.client.Withdraw(ctx, reading("", withdrawal(answered, "")))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	ask, err = f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: answered}))
	require.NoError(t, err)
	require.Equal(t, "answered", ask.Msg.GetAsk().GetState())
	require.Equal(t, option, ask.Msg.GetAsk().GetAnswer())
}

func TestAServiceSenderWithdrawsBySubjectKey(t *testing.T) {
	ctx := context.Background()
	f := newReaderFixture(t)
	again := f.ask(t, "bearer:snd-desk", "again", func(m *v1.AskRequest) { m.SubjectKey = "desk/again" })
	byKey, err := f.client.Withdraw(ctx, reading("bearer:snd-desk", &v1.WithdrawRequest{SubjectKey: "desk/again", Reason: "Answered elsewhere."}))
	require.NoError(t, err)
	require.Equal(t, again, byKey.Msg.GetAskId(), "a sender closes its ask by subject key too")
	require.Equal(t, "withdrawn", byKey.Msg.GetState())
}
