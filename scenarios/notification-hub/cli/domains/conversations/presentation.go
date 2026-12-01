package conversations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
)

func anonymousHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment}}
}

func (s *service) revisePresentation(ctx cliapp.RunContext) error {
	askID := strings.TrimSpace(ctx.Positional("id"))
	revision, err := strconv.Atoi(ctx.Flag("revision"))
	if askID == "" || err != nil || revision < 0 {
		return fmt.Errorf("give an exact ask ID and a nonnegative --revision")
	}
	body := map[string]any{"revision": revision}
	for flag, key := range map[string]string{
		"big-picture": "big_picture", "technical-details": "technical_details", "decision-kind": "decision_kind",
		"decision-family": "decision_family", "decision-cause": "decision_cause",
	} {
		if value := given(ctx, flag); value != nil {
			body[key] = *value
		}
	}
	if deadline := given(ctx, "extend-to"); deadline != nil {
		body["extend_to"] = *deadline
	}
	if question := given(ctx, "question"); question != nil {
		body["question"] = *question
	}
	for _, input := range []struct {
		flag, field string
		values      []string
	}{
		{"option-label", "option_labels", ctx.FlagValues("option-label")},
		{"form-prompt", "question_prompts", ctx.FlagValues("form-prompt")},
	} {
		flags := input.values
		if len(flags) == 0 {
			continue
		}
		labels := make(map[string]string, len(flags))
		for _, flag := range flags {
			key, label, ok := strings.Cut(flag, "=")
			key = strings.TrimSpace(key)
			if !ok || key == "" || strings.TrimSpace(label) == "" {
				return fmt.Errorf("--%s requires KEY=TEXT", input.flag)
			}
			if _, exists := labels[key]; exists {
				return fmt.Errorf("--%s repeats key %q", input.flag, key)
			}
			labels[key] = label
		}
		body[input.field] = labels
	}
	if filename := ctx.Flag("explainer"); filename != "" {
		hash, err := s.uploadPresentationPage(filename)
		if err != nil {
			return err
		}
		body["explainer_sha256"] = hash
	}
	if len(body) == 1 {
		return fmt.Errorf("give at least one presentation change")
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	endpoint := s.presentationURL(askID)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPatch, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := anonymousHTTPClient(s.requestTimeout).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("revise presentation: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(message)))
	}
	if ctx.JSON() {
		return json.NewEncoder(ctx.Stdout()).Encode(map[string]string{"ask_id": askID, "outcome": "accepted"})
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Presentation update accepted for ask %s.", askID)}})
}

func (s *service) uploadPresentationPage(filename string) (string, error) {
	const maxPageBytes = 2 << 20
	file, err := os.Open(filename)
	if err != nil {
		return "", err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxPageBytes+1))
	if err != nil {
		return "", err
	}
	if len(content) > maxPageBytes {
		return "", fmt.Errorf("explainer exceeds 2 MiB")
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	_, err = s.anonymousClient(uploadTimeout).PutAttachmentBlob(context.Background(), connect.NewRequest(&v1.PutAttachmentBlobRequest{
		Sha256: hash, Content: content,
	}))
	return hash, err
}

func (s *service) presentationURL(askID string) string {
	return strings.TrimRight(s.apiRoot(), "/") + "/api/v1/conversations/asks/" + url.PathEscape(askID) + "/presentation"
}

func (s *service) presentationRevision(ctx cliapp.RunContext) error {
	askID := strings.TrimSpace(ctx.Positional("id"))
	subject := strings.TrimSpace(ctx.Flag("subject-key"))
	if (askID == "") == (subject == "") {
		return fmt.Errorf("give exactly one of the ask ID or --subject-key")
	}
	endpoint := s.presentationURL(askID)
	if subject != "" {
		endpoint = strings.TrimRight(s.apiRoot(), "/") + "/api/v1/conversations/presentation-reference?" + url.Values{"subject_key": {subject}}.Encode()
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := anonymousHTTPClient(s.requestTimeout).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("read presentation revision: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(message)))
	}
	var body struct {
		AskID    string `json:"ask_id,omitempty"`
		Revision *int   `json:"revision"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body); err != nil {
		return fmt.Errorf("read presentation revision: %w", err)
	}
	if body.Revision == nil || *body.Revision < 0 {
		return fmt.Errorf("Notification Hub returned no valid presentation revision")
	}
	if subject != "" && body.AskID == "" {
		return fmt.Errorf("Notification Hub returned no decision ID for the subject")
	}
	if ctx.JSON() {
		return json.NewEncoder(ctx.Stdout()).Encode(body)
	}
	if subject != "" {
		_, err = fmt.Fprintf(ctx.Stdout(), "%s %d\n", body.AskID, *body.Revision)
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), *body.Revision)
	return err
}

func (s *service) queueReadiness(ctx cliapp.RunContext) error {
	endpoint := strings.TrimRight(s.apiRoot(), "/") + "/api/v1/conversations/queue-readiness"
	resp, err := anonymousHTTPClient(s.requestTimeout).Get(endpoint)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("read queue readiness: HTTP %d", resp.StatusCode)
	}
	var counts struct {
		Open                      int `json:"open"`
		Ready                     int `json:"ready"`
		NeedsWork                 int `json:"needs_work"`
		Refused                   int `json:"refused"`
		Ungraded                  int `json:"ungraded"`
		Overdue                   int `json:"overdue"`
		WithoutDelivery           int `json:"without_delivery"`
		UnroutableWithoutDelivery int `json:"unroutable_without_delivery"`
		OverdueWithoutDelivery    int `json:"overdue_without_delivery"`
		Findings                  struct {
			Producer int `json:"producer"`
			Page     int `json:"page"`
			Hub      int `json:"hub"`
			Related  int `json:"related"`
		} `json:"findings"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&counts); err != nil {
		return fmt.Errorf("read queue readiness: %w", err)
	}
	if ctx.JSON() {
		return json.NewEncoder(ctx.Stdout()).Encode(counts)
	}
	_, err = fmt.Fprintf(ctx.Stdout(), "%d open · %d ready · %d need work · %d refused · %d ungraded · %d without a delivery receipt (%d unroutable) · %d past deadline (%d without a delivery receipt)\n%d with producer findings · %d with page findings · %d with Hub findings · %d flagged as related\n",
		counts.Open, counts.Ready, counts.NeedsWork, counts.Refused, counts.Ungraded, counts.WithoutDelivery, counts.UnroutableWithoutDelivery, counts.Overdue, counts.OverdueWithoutDelivery,
		counts.Findings.Producer, counts.Findings.Page, counts.Findings.Hub, counts.Findings.Related)
	return err
}

func (s *service) decisionFamily(ctx cliapp.RunContext) error {
	family := strings.TrimSpace(ctx.Positional("family"))
	if family == "" {
		return fmt.Errorf("give the exact decision family")
	}
	endpoint := strings.TrimRight(s.apiRoot(), "/") + "/api/v1/conversations/decision-family?" + url.Values{"family": {family}}.Encode()
	resp, err := anonymousHTTPClient(s.requestTimeout).Get(endpoint)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("read decision family: HTTP %d", resp.StatusCode)
	}
	var page struct {
		Decisions []struct {
			AskID     string `json:"ask_id"`
			Revision  int    `json:"revision"`
			Readiness string `json:"readiness"`
		} `json:"decisions"`
		Truncated bool `json:"truncated"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&page); err != nil {
		return fmt.Errorf("read decision family: %w", err)
	}
	if ctx.JSON() {
		return json.NewEncoder(ctx.Stdout()).Encode(page)
	}
	if len(page.Decisions) == 0 {
		_, err = fmt.Fprintln(ctx.Stdout(), "No open decisions in this family.")
		return err
	}
	for _, member := range page.Decisions {
		grade := member.Readiness
		if grade == "" {
			grade = "ungraded"
		}
		if _, err := fmt.Fprintf(ctx.Stdout(), "%s  revision %d  %s\n", member.AskID, member.Revision, grade); err != nil {
			return err
		}
	}
	if page.Truncated {
		_, err = fmt.Fprintln(ctx.Stdout(), "Showing the 100 newest open decisions.")
	}
	return err
}
