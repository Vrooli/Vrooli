package gmail

import (
	"bytes"
	"context"

	"encoding/base64"
	"fmt"
	"net/url"
	"testing"
	"vrooli-mail/internal/communication"
)

func TestSentRecoveryReaderChecksBindingLabelsAndProviderIdentity(t *testing.T) {
	ctx := context.Background()
	calls := 0
	sent := true
	r := Reader{Gateway: readGatewayFixture(func(_ context.Context, binding, path string, q url.Values, _ int64) (int, []byte, error) {
		calls++
		if binding != "binding" {
			t.Fatalf("wrong binding %s", binding)
		}
		if path == "/sent-lookup" {
			if q.Get("rfcMessageId") != "<unique@example.test>" || q.Get("pageToken") != "next" {
				t.Fatalf("query %v", q)
			}
			return 200, []byte(`{"messages":[{"id":"msg_1","threadId":"thread_1"}]}`), nil
		}
		if path == "/raw/msg_1" {
			label := "SENT"
			if !sent {
				label = "INBOX"
			}
			return 200, []byte(fmt.Sprintf(`{"id":"msg_1","threadId":"thread_1","labelIds":[%q],"raw":%q}`, label, base64.RawURLEncoding.EncodeToString([]byte("synthetic message")))), nil
		}
		t.Fatalf("unexpected path %s", path)
		return 0, nil, nil
	})}
	page, err := r.FindSentCandidates(ctx, "binding", "<unique@example.test>", "next", 10)
	if err != nil || len(page.Messages) != 1 {
		t.Fatalf("page %+v %v", page, err)
	}
	raw, err := r.GetRawSentMessage(ctx, "binding", "msg_1")
	if err != nil || string(raw.Raw) != "synthetic message" || raw.ThreadID != "thread_1" {
		t.Fatalf("raw %+v %v", raw, err)
	}
	sent = false
	if _, err = r.GetRawSentMessage(ctx, "binding", "msg_1"); err == nil {
		t.Fatal("non-sent message accepted")
	}
	before := calls
	if _, err = r.FindSentCandidates(ctx, "binding", "<x@y> OR in:inbox", "", 10); err == nil || calls != before {
		t.Fatal("unsafe query reached gateway")
	}
}

func TestSentFinderRequiresUniqueExactContent(t *testing.T) {
	ctx := context.Background()
	snapshot := communication.Snapshot{AccountID: "account", ProviderID: "gmail", ProviderAccountID: "provider", BindingID: "binding", Sender: "owner@example.test", To: []string{"target@example.test"}, Subject: "Subject", TextBody: "Exact body"}
	expected, err := communication.BuildMIME(ctx, snapshot, "<unique@example.test>", nil)
	if err != nil {
		t.Fatal(err)
	}
	actual := append([]byte("Received: provider-added\r\n"), expected...)
	if !sameSentMessage(expected, actual) {
		t.Fatal("provider-added transit header should be allowed")
	}
	if sameSentMessage(expected, bytes.Replace(actual, []byte("target@example.test"), []byte("other@example.test"), 1)) {
		t.Fatal("changed recipient accepted")
	}
	if sameSentMessage(expected, bytes.Replace(actual, []byte("Exact body"), []byte("other body"), 1)) { // Body is base64; change below instead.
		changed := append([]byte(nil), actual...)
		changed[len(changed)-4] ^= 1
		if sameSentMessage(expected, changed) {
			t.Fatal("changed body accepted")
		}
	} else {
		t.Fatal("unchanged encoded body unexpectedly rejected")
	}
	if sameSentMessage(expected, append([]byte("Resent-To: other@example.test\r\n"), actual...)) {
		t.Fatal("resent header accepted")
	}
	encoded := base64.RawURLEncoding.EncodeToString(actual)
	page := `{"messages":[{"id":"msg","threadId":"thread"}]}`
	reader := Reader{Gateway: readGatewayFixture(func(_ context.Context, _ string, path string, _ url.Values, _ int64) (int, []byte, error) {
		if path == "/sent-lookup" {
			return 200, []byte(page), nil
		}
		return 200, []byte(fmt.Sprintf(`{"id":"msg","threadId":"thread","labelIds":["SENT"],"raw":%q}`, encoded)), nil
	})}
	finder := SentFinder{Reader: reader}
	receipt, err := finder.FindSent(ctx, "binding", "<unique@example.test>", snapshot)
	if err != nil || receipt.MessageID != "msg" {
		t.Fatalf("receipt %+v %v", receipt, err)
	}
	page = `{"messages":[{"id":"msg","threadId":"thread"}],"nextPageToken":"more"}`
	if _, err = finder.FindSent(ctx, "binding", "<unique@example.test>", snapshot); err == nil {
		t.Fatal("incomplete search accepted")
	}
	page = `{"messages":[]}`
	if _, err = finder.FindSent(ctx, "binding", "<unique@example.test>", snapshot); err == nil {
		t.Fatal("empty search treated as sent")
	}
}
