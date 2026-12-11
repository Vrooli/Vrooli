package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const commandOutputCap = 64 << 20

func ingestCommand(ctx context.Context, source Source) ([]Row, int, []string, error) {
	cwd := source.Path
	info, err := os.Stat(cwd)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("inspect command working directory: %w", err)
	}
	if info.Mode().IsRegular() {
		cwd = filepath.Dir(cwd)
	}
	timeout := source.TimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	command := exec.CommandContext(runCtx, source.Command[0], source.Command[1:]...)
	command.Dir = cwd
	command.Env = os.Environ()
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, 0, nil, err
	}
	var stderr strings.Builder
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return nil, 0, nil, fmt.Errorf("start command adapter: %w", err)
	}
	body, readErr := io.ReadAll(io.LimitReader(stdout, commandOutputCap+1))
	if readErr != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		return nil, 0, nil, fmt.Errorf("read command adapter output: %w", readErr)
	}
	if len(body) > commandOutputCap {
		_ = command.Process.Kill()
	}
	waitErr := command.Wait()
	if len(body) > commandOutputCap {
		return nil, 0, nil, fmt.Errorf("command adapter output exceeds %d bytes", commandOutputCap)
	}
	if waitErr != nil {
		return nil, 0, nil, fmt.Errorf("command adapter failed: %w: %s", waitErr, strings.TrimSpace(stderr.String()))
	}
	rows := make([]Row, 0)
	lines := strings.Split(string(body), "\n")
	for index, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var row Row
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, 0, nil, fmt.Errorf("command output line %d is not a JSON object: %w", index+1, err)
		}
		if row == nil {
			return nil, 0, nil, fmt.Errorf("command output line %d is null", index+1)
		}
		setDefault(row, "id", "command:"+shortHash(source.Path, fmt.Sprint(index), line)[:32])
		setDefault(row, "source", "command")
		setDefault(row, "repo", sourceRepo(cwd))
		setDefault(row, "task_family", "command")
		setDefault(row, "group", "command:"+source.Path)
		applyGroup(row, source)
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, 0, nil, errors.New("command adapter produced no JSON rows")
	}
	return rows, 0, nil, nil
}
