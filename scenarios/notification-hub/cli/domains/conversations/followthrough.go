package conversations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

func (s *service) reportFollowthrough(ctx cliapp.RunContext) error {
	askID := strings.TrimSpace(ctx.Positional("id"))
	if askID == "" {
		return fmt.Errorf("give the decision ID")
	}
	payload, err := json.Marshal(map[string]string{
		"state": ctx.Flag("state"), "summary": ctx.Flag("summary"),
		"run_ref": ctx.Flag("run-ref"), "result_url": ctx.Flag("result-url"),
	})
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(s.apiRoot(), "/") + "/api/v1/conversations/asks/" + url.PathEscape(askID) + "/followthrough"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("report follow-through: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(message)))
	}
	if ctx.JSON() {
		_, err := io.Copy(ctx.Stdout(), resp.Body)
		return err
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Saved follow-through for decision %s.", askID)},
	})
}
