// Package phone exposes the phone communications channel to the CLI: the
// typed Connect-RPC reads plus the local macOS reader verb that runs on the
// bridge-dispatched node.
package phone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone"
	phoneconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone/phone_v1connect"

	"vrooli-mail/cli/internal/chatdb"
)

// Register wires the phone group: five typed reads/writes plus the local reader
// verb.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, base := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: phoneconnect.NewPhoneServiceClient(httpClient, base)}
	return cliapp.LoadFromManifestPrimitives(manifest, "phone", map[string]cliapp.PrimitiveHandler{
		phoneconnect.PhoneServiceName + ".ListPhoneAccounts": cliapp.ProtoList(h.listAccounts, h.listAccountsReport),
		phoneconnect.PhoneServiceName + ".ListPhoneMessages": cliapp.ProtoList(h.listMessages, h.listMessagesReport),
		phoneconnect.PhoneServiceName + ".WaitForPhoneCode":  cliapp.ProtoList(h.waitCode, h.waitCodeReport),
		phoneconnect.PhoneServiceName + ".SyncPhoneReader":   cliapp.ProtoMutation(h.syncReader, h.syncReaderReport),
		phoneconnect.PhoneServiceName + ".GetSetupStatus":    cliapp.ProtoList(h.setupStatus, h.setupStatusReport),
		"reader": {Run: h.reader},
	})
}

type handlers struct {
	client phoneconnect.PhoneServiceClient
}

func (h *handlers) listAccounts(_ cliapp.OperationContext) (*pb.ListPhoneAccountsResponse, error) {
	resp, err := h.client.ListPhoneAccounts(context.Background(), connect.NewRequest(&pb.ListPhoneAccountsRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list phone accounts", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("phone account list response missing")
	}
	return resp.Msg, nil
}

func (*handlers) listAccountsReport(_ cliapp.OperationContext, msg *pb.ListPhoneAccountsResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Accounts))
	for _, a := range msg.Accounts {
		if a != nil {
			items = append(items, fmt.Sprintf("%s · %s · %s (%s)", safe(a.Id), safe(a.Address), safe(a.Provider), safe(a.Platform)))
		}
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d phone account(s).", len(items))}, ResultsHeading: "Phone accounts", Results: items}
}

func (h *handlers) listMessages(ctx cliapp.OperationContext) (*pb.ListPhoneMessagesResponse, error) {
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("limit must be between 1 and 100")
	}
	resp, err := h.client.ListPhoneMessages(context.Background(), connect.NewRequest(&pb.ListPhoneMessagesRequest{AccountId: ctx.Flag("account"), Limit: int32(limit)}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list phone messages", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("phone message list response missing")
	}
	return resp.Msg, nil
}

func (*handlers) listMessagesReport(_ cliapp.OperationContext, msg *pb.ListPhoneMessagesResponse) cliapp.ListReport {
	items := make([]string, 0, len(msg.Messages))
	for _, m := range msg.Messages {
		if m != nil {
			items = append(items, fmt.Sprintf("%s · %s · %s\n%s", safe(m.MessageId), safe(m.Sender), time.UnixMilli(m.ReceivedUnixMs).UTC().Format(time.RFC3339), safe(m.Body)))
		}
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d captured phone message(s).", len(items))}, ResultsHeading: "Phone messages", Results: items}
}

// defaultCodeWindow is how far back WaitForPhoneCode looks when the caller
// supplies no `since` timestamp. It matches the manifest's documented default.
const defaultCodeWindow = 15 * time.Minute

// resolveSince turns the optional `since` flag into the request's Unix-seconds
// lower bound: the caller's value when present, otherwise the default window
// before now.
func resolveSince(raw string, now time.Time) (int64, error) {
	if value := strings.TrimSpace(raw); value != "" {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf("since must be a non-negative Unix timestamp")
		}
		return parsed, nil
	}
	return now.Add(-defaultCodeWindow).Unix(), nil
}

func (h *handlers) waitCode(ctx cliapp.OperationContext) (*pb.WaitForPhoneCodeResponse, error) {
	timeout, err := strconv.Atoi(ctx.Flag("timeout"))
	if err != nil || timeout < 0 || timeout > 60 {
		return nil, fmt.Errorf("timeout must be between 0 and 60 seconds")
	}
	// The manifest documents `since` as optional ("default last 15 minutes"), so
	// an absent flag must resolve to that window rather than fail: the caller
	// reaching for a code usually does not know a timestamp.
	since, err := resolveSince(ctx.Flag("since"), time.Now())
	if err != nil {
		return nil, err
	}
	req := &pb.WaitForPhoneCodeRequest{AccountId: ctx.Flag("account"), SenderQuery: ctx.Flag("sender"), Purpose: ctx.Flag("purpose"), SinceUnix: since, TimeoutSeconds: int32(timeout), ExcludeCode: ctx.Flag("exclude")}
	resp, err := h.client.WaitForPhoneCode(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, cliapp.WrapAPIError("wait for phone verification code", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("phone verification code response missing")
	}
	return resp.Msg, nil
}

func (*handlers) waitCodeReport(_ cliapp.OperationContext, msg *pb.WaitForPhoneCodeResponse) cliapp.ListReport {
	items := []string{}
	if msg.Found {
		items = append(items, fmt.Sprintf("Code: %s", safe(msg.Code)))
		items = append(items, fmt.Sprintf("Message: %s · %s", safe(msg.MessageId), safe(msg.Sender)))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Found: %t; scope: %s.", msg.Found, safe(msg.SearchScope))}, ResultsHeading: "Phone verification code", Results: items}
}

// syncReader runs the macOS reader on the phone's bridge node and ingests its
// report. It is the on-demand form of the phone channel's reader sync: the
// control plane dispatches the reader and stores what it read, so the captured
// messages can answer the read surface and the code service.
func (h *handlers) syncReader(ctx cliapp.OperationContext) (*pb.SyncPhoneReaderResponse, error) {
	limit, err := strconv.Atoi(ctx.Flag("limit"))
	if err != nil || limit < 1 || limit > 200 {
		return nil, fmt.Errorf("limit must be between 1 and 200")
	}
	resp, err := h.client.SyncPhoneReader(context.Background(), connect.NewRequest(&pb.SyncPhoneReaderRequest{AccountId: ctx.Flag("account"), Limit: int32(limit)}))
	if err != nil {
		return nil, cliapp.WrapAPIError("sync phone reader", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("phone reader sync response missing")
	}
	return resp.Msg, nil
}

func (*handlers) syncReaderReport(_ cliapp.OperationContext, msg *pb.SyncPhoneReaderResponse) cliapp.MutationReport {
	report := cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Read %d message(s) from node %s; captured %d new, %d already held.", msg.MessagesRead, safe(msg.NodeId), msg.MessagesIngested, msg.MessagesDuplicate)},
	}
	if !msg.ReaderAvailable {
		report.Changes = append(report.Changes, "The reader reported it is not available on the node; check Messages sign-in, Full Disk Access, and Text Message Forwarding.")
	}
	report.NextCommand = append(report.NextCommand, fmt.Sprintf("vrooli-mail phone messages --account %s", safe(msg.AccountId)))
	return report
}

func (h *handlers) setupStatus(ctx cliapp.OperationContext) (*pb.SetupStatus, error) {
	resp, err := h.client.GetSetupStatus(context.Background(), connect.NewRequest(&pb.GetSetupStatusRequest{Kind: "phone", Platform: ctx.Flag("platform")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read phone setup status", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("phone setup status response missing")
	}
	return resp.Msg, nil
}

func (*handlers) setupStatusReport(_ cliapp.OperationContext, msg *pb.SetupStatus) cliapp.ListReport {
	items := make([]string, 0, len(msg.Steps))
	for _, step := range msg.Steps {
		if step != nil {
			items = append(items, fmt.Sprintf("%s: %s — %s", safe(step.Id), safe(step.Status), safe(step.Detail)))
		}
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("platform %s; ready: %t; signed_in: %t; forwarding: %t; fda: %t.", safe(msg.Platform), msg.Ready, msg.MessagesSignedIn, msg.ForwardingEnabled, msg.FdaGranted)},
		ResultsHeading: "Setup steps", Results: items,
	}
}

// reader runs on the macOS node. It diagnoses readiness and reads recent
// messages from chat.db, decoding the attributedBody blob. It never gates on
// `text IS NOT NULL`. Codes are redacted by default so a diagnostic never
// prints a live verification code.
func (h *handlers) reader(ctx cliapp.RunContext) error {
	reader := chatdb.Reader{DBPath: ctx.Flag("db")}
	diag := reader.Diagnose(context.Background())

	var messages []chatdb.Message
	if !ctx.BoolFlag("diagnose-only") {
		limit, err := strconv.Atoi(ctx.Flag("limit"))
		if err != nil || limit < 1 || limit > 200 {
			return fmt.Errorf("limit must be between 1 and 200")
		}
		items, err := reader.Read(context.Background(), limit)
		if err != nil {
			// A read failure is not fatal to the diagnosis; report readiness
			// and surface the read error alongside it.
			diag.Detail = strings.TrimSpace(diag.Detail + "; read: " + err.Error())
		} else {
			messages = items
		}
	}
	redact := ctx.Flag("redact-codes") != "false"

	reportToken := strings.TrimSpace(ctx.Flag("report-token"))
	if reportToken == "" {
		reportToken = strings.TrimSpace(os.Getenv("VROOLI_MAIL_PHONE_INGEST_TOKEN"))
	}
	if url := strings.TrimSpace(ctx.Flag("report-url")); url != "" {
		if err := postReaderStatus(context.Background(), url, reportToken, diag); err != nil {
			return fmt.Errorf("report reader status: %w", err)
		}
	}
	if url := strings.TrimSpace(ctx.Flag("ingest-url")); url != "" {
		for _, msg := range messages {
			if err := postIngest(context.Background(), url, reportToken, msg); err != nil {
				return fmt.Errorf("ingest message %s: %w", msg.MessageID, err)
			}
		}
	}

	if ctx.JSON() {
		return writeJSON(ctx, readerJSON(diag, messages, redact))
	}
	return writeHuman(ctx, diag, messages, redact)
}

type readerDiagnosisJSON struct {
	ReaderAvailable   bool  `json:"reader_available"`
	MessagesSignedIn  bool  `json:"messages_signed_in"`
	ForwardingEnabled bool  `json:"forwarding_enabled"`
	FDAGranted        bool  `json:"fda_granted"`
	LastMessageUnixMS int64 `json:"last_message_unix_ms"`
	// SelfNumber is the device's own number derived from chat.db; empty when it
	// could not be derived.
	SelfNumber string `json:"self_number"`
	Detail     string `json:"detail"`
}

type readerMessageJSON struct {
	MessageID      string `json:"message_id"`
	Source         string `json:"source"`
	Sender         string `json:"sender"`
	ReceivedUnixMS int64  `json:"received_unix_ms"`
	Body           string `json:"body"`
	Platform       string `json:"platform"`
}

type readerOutput struct {
	Diagnosis readerDiagnosisJSON `json:"diagnosis"`
	Messages  []readerMessageJSON `json:"messages"`
}

func readerJSON(diag chatdb.Diagnosis, messages []chatdb.Message, redact bool) readerOutput {
	out := readerOutput{
		Diagnosis: readerDiagnosisJSON{
			ReaderAvailable: diag.ReaderAvailable, MessagesSignedIn: diag.MessagesSignedIn,
			ForwardingEnabled: diag.ForwardingEnabled, FDAGranted: diag.FDAGranted,
			LastMessageUnixMS: diag.LastMessageUnixMS, SelfNumber: diag.SelfNumber, Detail: diag.Detail,
		},
		Messages: make([]readerMessageJSON, 0, len(messages)),
	}
	for _, m := range messages {
		body := m.Body
		if redact {
			body = redactCodes(body)
		}
		out.Messages = append(out.Messages, readerMessageJSON{
			MessageID: m.MessageID, Source: m.Source, Sender: m.Sender,
			ReceivedUnixMS: m.ReceivedUnixMS, Body: body, Platform: m.Platform,
		})
	}
	return out
}

func writeJSON(ctx cliapp.RunContext, payload readerOutput) error {
	enc := json.NewEncoder(ctx.Stdout())
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}

func writeHuman(ctx cliapp.RunContext, diag chatdb.Diagnosis, messages []chatdb.Message, redact bool) error {
	out := ctx.Stdout()
	fmt.Fprintf(out, "Reader: available=%t signed_in=%t forwarding=%t full_disk_access=%t\n", diag.ReaderAvailable, diag.MessagesSignedIn, diag.ForwardingEnabled, diag.FDAGranted)
	if diag.LastMessageUnixMS > 0 {
		fmt.Fprintf(out, "Last inbound message: %s\n", time.UnixMilli(diag.LastMessageUnixMS).UTC().Format(time.RFC3339))
	}
	fmt.Fprintf(out, "Detail: %s\n", diag.Detail)
	if diag.SelfNumber != "" {
		fmt.Fprintf(out, "Self number: %s\n", safe(diag.SelfNumber))
	}
	for _, m := range messages {
		body := m.Body
		if redact {
			body = redactCodes(body)
		}
		fmt.Fprintf(out, "- %s %s %s\n  %s\n", safe(m.Sender), time.UnixMilli(m.ReceivedUnixMS).UTC().Format(time.RFC3339), safe(m.MessageID), safe(body))
	}
	return nil
}

// redactCodes masks every 4-8 digit run so a diagnostic preview never exposes a
// live verification code.
func redactCodes(text string) string {
	var b strings.Builder
	run := 0
	for _, r := range text {
		if r >= '0' && r <= '9' {
			run++
			continue
		}
		if run >= 4 && run <= 8 {
			b.WriteString(strings.Repeat("*", run))
		} else if run > 0 {
			b.WriteString(strings.Repeat("0", run))
		}
		run = 0
		b.WriteRune(r)
	}
	if run >= 4 && run <= 8 {
		b.WriteString(strings.Repeat("*", run))
	} else if run > 0 {
		b.WriteString(strings.Repeat("0", run))
	}
	return b.String()
}

func postReaderStatus(ctx context.Context, url, token string, diag chatdb.Diagnosis) error {
	body := map[string]any{
		"platform":             "ios",
		"node_id":              hostname(),
		"reader_available":     diag.ReaderAvailable,
		"messages_signed_in":   diag.MessagesSignedIn,
		"forwarding_enabled":   diag.ForwardingEnabled,
		"fda_granted":          diag.FDAGranted,
		"last_message_unix_ms": diag.LastMessageUnixMS,
		"detail":               diag.Detail,
	}
	return postJSON(ctx, url, token, body)
}

func postIngest(ctx context.Context, url, token string, msg chatdb.Message) error {
	body := map[string]any{
		"platform":    msg.Platform,
		"source":      msg.Source,
		"sender":      msg.Sender,
		"body":        msg.Body,
		"message_id":  msg.MessageID,
		"received_at": time.UnixMilli(msg.ReceivedUnixMS).UTC().Format(time.RFC3339),
	}
	return postJSON(ctx, url, token, body)
}

func postJSON(ctx context.Context, url, token string, body any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("server returned %d", resp.StatusCode)
	}
	return nil
}

func hostname() string {
	name, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return name
}

// safe quotes provider-controlled values so terminal escape sequences cannot
// be injected through a message or sender.
func safe(value string) string { return strconv.QuoteToASCII(value) }
