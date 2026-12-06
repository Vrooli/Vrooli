package gmail

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

type readGatewayFixture func(context.Context, string, string, url.Values, int64) (int, []byte, error)

func TestGetAttachmentValidatesProviderBytesAndIDs(t *testing.T) {
	body := `{"size":5,"data":"aGVsbG8"}`
	calls := 0
	r := Reader{Gateway: readGatewayFixture(func(_ context.Context, binding, path string, _ url.Values, limit int64) (int, []byte, error) {
		calls++
		if binding != "binding" || path != "/attachments/message/attachment" || limit != 32<<20 {
			t.Fatalf("request %s %s %d", binding, path, limit)
		}
		return 200, []byte(body), nil
	})}
	data, err := r.GetAttachment(context.Background(), "binding", "message", "attachment")
	if err != nil || string(data) != "hello" {
		t.Fatalf("data %q %v", data, err)
	}
	if _, err = r.GetAttachment(context.Background(), "binding", "../message", "attachment"); err == nil || calls != 1 {
		t.Fatal("unsafe ID reached gateway")
	}
	body = `{"size":4,"data":"aGVsbG8"}`
	if _, err = r.GetAttachment(context.Background(), "binding", "message", "attachment"); err == nil {
		t.Fatal("mismatched size accepted")
	}
	body = `{"size":20971521,"data":""}`
	if _, err = r.GetAttachment(context.Background(), "binding", "message", "attachment"); !errors.Is(err, ErrMessageTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
}

func (f readGatewayFixture) Read(ctx context.Context, binding, path string, q url.Values, limit int64) (int, []byte, error) {
	return f(ctx, binding, path, q, limit)
}
func TestReadPagesUseExactBindingAndSurfaceHistoryExpiry(t *testing.T) {
	calls := 0
	r := Reader{Gateway: readGatewayFixture(func(_ context.Context, binding, path string, q url.Values, _ int64) (int, []byte, error) {
		calls++
		if binding != "binding" {
			t.Fatalf("binding %s", binding)
		}
		switch calls {
		case 1:
			if path != "/messages" || q.Get("pageToken") != "page +" || q.Get("maxResults") != "50" || q.Get("includeSpamTrash") != "true" {
				t.Fatalf("message request %s %v", path, q)
			}
			return 200, []byte(`{"messages":[{"id":"m","threadId":"t"}],"nextPageToken":"next"}`), nil
		case 2:
			if path != "/history" || q.Get("startHistoryId") != "12" {
				t.Fatalf("history %s %v", path, q)
			}
			return 200, []byte(`{"history":[{"id":"13","labelsAdded":[{"message":{"id":"m","threadId":"t"},"labelIds":["INBOX"]}]}],"historyId":"14"}`), nil
		default:
			return 404, nil, nil
		}
	})}
	page, err := r.ListMessages(context.Background(), "binding", "page +", 50)
	if err != nil || len(page.Messages) != 1 || page.NextPageToken != "next" {
		t.Fatalf("messages %+v %v", page, err)
	}
	history, err := r.ListHistory(context.Background(), "binding", "12", "", 100)
	if err != nil || history.HistoryID != "14" || len(history.History) != 1 || len(history.History[0].LabelsAdded[0].LabelIDs) != 1 {
		t.Fatalf("history %+v %v", history, err)
	}
	if _, err = r.ListHistory(context.Background(), "binding", "12", "", 100); !errors.Is(err, ErrHistoryExpired) {
		t.Fatalf("expired %v", err)
	}
}
func TestReadRejectsMalformedAndUnavailableResponses(t *testing.T) {
	for name, body := range map[string]string{"missing thread": `{"messages":[{"id":"m"}]}`, "oversized": strings.Repeat("x", maxResponseBytes+1), "malformed": `{`} {
		t.Run(name, func(t *testing.T) {
			r := Reader{Gateway: readGatewayFixture(func(context.Context, string, string, url.Values, int64) (int, []byte, error) {
				return 200, []byte(body), nil
			})}
			if _, err := r.ListMessages(context.Background(), "binding", "", 1); !errors.Is(err, ErrReadUnavailable) {
				t.Fatal(err)
			}
		})
	}
	if _, err := (Reader{}).GetProfile(context.Background(), "binding"); !errors.Is(err, ErrReadUnavailable) {
		t.Fatal(err)
	}
}
func TestProfileAndFullMessagePreserveMIMEAndRequireExactIdentity(t *testing.T) {
	calls := 0
	r := Reader{Gateway: readGatewayFixture(func(_ context.Context, _ string, path string, q url.Values, _ int64) (int, []byte, error) {
		calls++
		switch calls {
		case 1:
			if path != "/profile" {
				t.Fatal(path)
			}
			return 200, []byte(`{"emailAddress":"person@example.test","historyId":"100"}`), nil
		case 2:
			if path != "/messages/abc_123" || q.Get("format") != "full" {
				t.Fatalf("%s %v", path, q)
			}
			return 200, []byte(`{"id":"abc_123","threadId":"thread","historyId":"101","payload":{"mimeType":"multipart/mixed","headers":[{"name":"Subject","value":"Hello"}],"parts":[{"mimeType":"text/plain","body":{"data":"aGVsbG8","size":5}},{"filename":"report.pdf","body":{"attachmentId":"attachment","size":42}}]}}`), nil
		case 3:
			return 200, []byte(`{"id":"other","threadId":"thread","payload":{}}`), nil
		default:
			return 404, nil, nil
		}
	})}
	profile, err := r.GetProfile(context.Background(), "binding")
	if err != nil || profile.HistoryID != "100" {
		t.Fatalf("profile %+v %v", profile, err)
	}
	message, err := r.GetMessage(context.Background(), "binding", "abc_123")
	if err != nil || message.Payload == nil || len(message.Payload.Parts) != 2 || message.Payload.Parts[1].Body.AttachmentID != "attachment" {
		t.Fatalf("message %+v %v", message, err)
	}
	if _, err = r.GetMessage(context.Background(), "binding", "abc_123"); !errors.Is(err, ErrReadUnavailable) {
		t.Fatalf("mismatch %v", err)
	}
	if _, err = r.GetMessage(context.Background(), "binding", "abc_123"); !errors.Is(err, ErrMessageGone) {
		t.Fatalf("deleted %v", err)
	}
	before := calls
	if _, err = r.GetMessage(context.Background(), "binding", "../profile"); !errors.Is(err, ErrReadUnavailable) || calls != before {
		t.Fatalf("unsafe %v", err)
	}
}
