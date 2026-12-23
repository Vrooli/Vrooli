package codecs

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/opencodearchive"
	"github.com/google/uuid"
)

var nativeSessionID = regexp.MustCompile(`^ses_[A-Za-z0-9]+$`)

// CompactBeforeResume holds the private server open through summary generation.
// A standalone POST exits after admission, before a summary exists.
func (c *OpenCode) CompactBeforeResume(ctx context.Context, req runner.ContinueRequest, env []string) error {
	status := c.compactGoalSession(ctx, req, env)
	req.OnCompaction(status)
	if status != "completed" {
		return fmt.Errorf("%w: %s", runner.ErrGoalCompaction, status)
	}
	return nil
}

func (c *OpenCode) compactGoalSession(ctx context.Context, req runner.ContinueRequest, env []string) string {
	if !c.capabilities().PrivateServer || !nativeSessionID.MatchString(req.SessionID) {
		return "unsupported"
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	password := uuid.NewString()
	cmd := exec.CommandContext(ctx, c.BinaryPath(), "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Dir, cmd.Env = req.WorkingDir, append(env, "OPENCODE_SERVER_PASSWORD="+password, "OPENCODE_SERVER_USERNAME=opencode")
	cmd.WaitDelay = time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "unavailable"
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		return "unavailable"
	}
	base := strings.TrimPrefix(scanner.Text(), "server listening on ")
	if !regexp.MustCompile(`^http://127\.0\.0\.1:[0-9]+$`).MatchString(base) {
		return "unavailable"
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	post, err := http.NewRequestWithContext(ctx, "POST", base+"/api/session/"+req.SessionID+"/compact", strings.NewReader("{}"))
	if err != nil {
		return "unavailable"
	}
	post.SetBasicAuth("opencode", password)
	post.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(post)
	if err != nil {
		return "unconfirmed"
	}
	defer resp.Body.Close()
	var ack struct {
		Data struct{ ID, SessionID, Type string }
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&ack) != nil || ack.Data.Type != "compaction" || ack.Data.SessionID != req.SessionID || ack.Data.ID == "" {
		return fmt.Sprintf("unconfirmed-%d", resp.StatusCode)
	}
	req.OnCompaction("queued")
	db := opencodearchive.DatabasePathForEnv(req.Environment)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "unconfirmed"
		case <-tick.C:
			if status := opencodearchive.CompactionStatus(ctx, db, req.SessionID, ack.Data.ID); status != "unknown" {
				return status
			}
		}
	}
}
