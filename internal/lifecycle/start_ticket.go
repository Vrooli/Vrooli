package lifecycle

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// Only a digest crosses the lock boundary. Caller contexts bound their
// respective waits, while all exported StartOptions select the mutation.
type startTicket struct {
	id     string
	digest string
}

func (r *Runner) startTicket(key scenarioruntime.InstanceKey, opts StartOptions) (startTicket, error) {
	opts.Context = nil
	opts.Operation = operationName(opts)
	opts.Variant = key.Normalize().Variant
	root, err := filepath.Abs(r.Root)
	if err != nil {
		return startTicket{}, err
	}
	intent := struct {
		Root, Target, Environment, BuildMode string
		Sandbox                              scenario.SandboxEnv
		Restart                              bool
		Options                              StartOptions
	}{root, key.Slug(), r.environmentProfile(), BuildModeForEnv(nil, os.Getenv), scenario.SandboxEnvFromEnv(), opts.stopFirst, opts}
	data, err := json.Marshal(intent)
	if err != nil {
		return startTicket{}, err
	}
	return startTicket{id: scenarioruntime.NewStartOperationID(), digest: fmt.Sprintf("%x", sha256.Sum256(data))}, nil
}

// On Windows the host lock reserves byte zero. A leading newline on ticketed
// locks keeps the complete owner announcement readable from offset one.
// Plain PID locks used by other operations retain their original encoding.
func writeScenarioOwner(f *os.File, pid int, ticket startTicket) error {
	body := strconv.Itoa(pid) + "\n"
	if ticket.id != "" {
		body = "\n" + body + "v1 " + ticket.id + " " + ticket.digest + "\n"
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err := f.WriteAt([]byte(body), 0)
	return err
}

func readScenarioOwner(f *os.File, name string) *ScenarioBusyError {
	busy := &ScenarioBusyError{Scenario: name}
	var buf [256]byte
	n, _ := f.ReadAt(buf[:], 0)
	lockedPrefix := n == 0
	if lockedPrefix {
		n, _ = f.ReadAt(buf[:], 1)
	}
	fields := strings.Fields(string(buf[:n]))
	if len(fields) > 0 && (!lockedPrefix || len(fields) == 4) {
		busy.HolderPID, _ = strconv.Atoi(fields[0])
	}
	if len(fields) == 4 && fields[1] == "v1" && len(fields[3]) == sha256.Size*2 {
		busy.start = startTicket{id: fields[2], digest: fields[3]}
	}
	return busy
}

func (r *Runner) scenarioLockOwner(name string) *ScenarioBusyError {
	unknown := &ScenarioBusyError{Scenario: name}
	dir, err := scenarioLockDir(r.Home)
	if err != nil {
		return unknown
	}
	f, err := os.Open(filepath.Join(dir, "scenario-"+sanitizeScenarioName(name)+".lock"))
	if err != nil {
		return unknown
	}
	defer f.Close()
	return readScenarioOwner(f, name)
}

var errAdmissionLost = errors.New("start owner exited before durable admission")

type pendingStart struct {
	holder      *ScenarioBusyError
	contendedAt time.Time
}

func (p pendingStart) matches(op scenarioruntime.StartOperation) bool {
	return op.InitiatorPID != nil && *op.InitiatorPID == p.holder.HolderPID &&
		(op.FinishedAt == nil || !op.FinishedAt.Before(p.contendedAt))
}
