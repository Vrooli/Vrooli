package hostreboot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

const (
	stewardPrepareTimeout  = 4 * time.Minute
	stewardRecoveryTimeout = 20 * time.Second
	stewardReceiptLimit    = 16 * 1024
)

type stewardParticipant struct {
	run func(context.Context, ...string) ([]byte, error)
}

// newStewardParticipant runs the installed steward adapter as its owning
// non-root account. The broker never executes that account's writable code as root.
func newStewardParticipant(uid uint32) (ownerParticipant, error) {
	if uid == 0 {
		return nil, errors.New("steward maintenance requires a non-root owner")
	}
	owner, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if err != nil {
		return nil, err
	}
	ownerGID, err := strconv.ParseUint(owner.Gid, 10, 32)
	if err != nil {
		return nil, err
	}
	rawGroups, err := owner.GroupIds()
	if err != nil {
		return nil, err
	}
	groups := make([]uint32, 0, len(rawGroups))
	for _, raw := range rawGroups {
		group, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return nil, err
		}
		groups = append(groups, uint32(group))
	}
	if !filepath.IsAbs(owner.HomeDir) {
		return nil, errors.New("steward owner home must be absolute")
	}
	portfolio, err := repocontract.RuntimeHomeEntryPath(owner.HomeDir, repocontract.HomeKeyPortfolio)
	if err != nil {
		return nil, fmt.Errorf("resolve Portfolio runtime-home entry for owner %s: %w", owner.Username, err)
	}
	script := filepath.Join(portfolio, "steward", "bin", "maintenance.py")
	return stewardParticipant{run: func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "/usr/bin/python3", append([]string{"-I", script}, args...)...)
		cmd.Env = []string{"HOME=" + owner.HomeDir, "STEWARD_PORTFOLIO=" + portfolio, "LC_ALL=C"}
		cmd.Dir = owner.HomeDir
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Credential: &syscall.Credential{Uid: uid, Gid: uint32(ownerGID), Groups: groups},
			Setpgid:    true,
		}
		cmd.Cancel = func() error {
			err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		cmd.WaitDelay = time.Second
		var output stewardReceiptBuffer
		cmd.Stdout = &output
		if err := cmd.Run(); err != nil {
			return nil, err
		}
		if output.buffer.Len() > stewardReceiptLimit {
			return nil, errors.New("steward maintenance receipt exceeds size limit")
		}
		return output.buffer.Bytes(), nil
	}}, nil
}

type stewardReceiptBuffer struct{ buffer bytes.Buffer }

func (b *stewardReceiptBuffer) Write(p []byte) (int, error) {
	remaining := min(len(p), stewardReceiptLimit+1-b.buffer.Len())
	_, _ = b.buffer.Write(p[:remaining])
	return len(p), nil
}

type stewardReceipt struct {
	OperationID json.RawMessage `json:"operation_id"`
	Fenced      *bool           `json:"fenced"`
	Drained     bool            `json:"drained"`
	Active      []string        `json:"active"`
}

func (p stewardParticipant) check(ctx context.Context) error {
	receipt, err := p.call(ctx, "status", "", 5*time.Second)
	if err == nil && (receipt.Fenced == nil || len(receipt.OperationID) == 0 || receipt.Active == nil) {
		return errors.New("steward maintenance status receipt is incomplete")
	}
	return err
}

func (p stewardParticipant) prepare(ctx context.Context, intent Intent) (Receipt, error) {
	receipt, err := p.call(ctx, "drain", intent.ID, stewardPrepareTimeout)
	if err != nil {
		return Receipt{}, err
	}
	if err := validateStewardDrain(intent.ID, receipt); err != nil {
		return Receipt{}, err
	}
	return Receipt{Token: intent.ID}, nil
}

func (p stewardParticipant) verify(ctx context.Context, intent Intent, checkpoint Receipt) error {
	if checkpoint.Token != intent.ID {
		return errors.New("steward checkpoint operation changed")
	}
	receipt, err := p.call(ctx, "status", "", 5*time.Second)
	if err != nil {
		return err
	}
	return validateStewardDrain(intent.ID, receipt)
}

func validateStewardDrain(operation string, receipt stewardReceipt) error {
	var id string
	if json.Unmarshal(receipt.OperationID, &id) != nil || id != operation ||
		receipt.Fenced == nil || !*receipt.Fenced || !receipt.Drained || receipt.Active == nil || len(receipt.Active) > 0 {
		return errors.New("steward did not confirm an exact drained maintenance fence")
	}
	return nil
}

func (p stewardParticipant) release(ctx context.Context, intent Intent, checkpoint *Receipt) error {
	if checkpoint != nil && checkpoint.Token != intent.ID {
		return errors.New("steward checkpoint operation changed")
	}
	receipt, err := p.call(ctx, "reopen", intent.ID, stewardRecoveryTimeout)
	if err != nil {
		return err
	}
	if string(receipt.OperationID) != "null" || receipt.Fenced == nil || *receipt.Fenced {
		return errors.New("steward did not confirm its maintenance fence reopened")
	}
	return nil
}

func (p stewardParticipant) call(ctx context.Context, action, id string, timeout time.Duration) (stewardReceipt, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	// Leave time for the adapter to emit its receipt and exit after the probe.
	probe := max(time.Until(deadline)-time.Second, 0)
	args := []string{action}
	if id != "" {
		args = append(args, id)
	}
	args = append(args, "--timeout-seconds", strconv.FormatFloat(probe.Seconds(), 'f', 3, 64))
	data, err := p.run(ctx, args...)
	if err != nil {
		return stewardReceipt{}, fmt.Errorf("steward maintenance %s: %w", action, err)
	}
	var receipt stewardReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return stewardReceipt{}, fmt.Errorf("invalid steward maintenance %s receipt: %w", action, err)
	}
	return receipt, nil
}
