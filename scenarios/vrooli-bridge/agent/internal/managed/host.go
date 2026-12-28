// Package managed keeps the background programs listed in
// platform-go/managedservice running on this computer. The control plane can
// only name a row and a digest. Where the program lives, how it starts and
// what it may be asked all come from the row compiled into this agent.
package managed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/platform-go/managedservice"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	"google.golang.org/protobuf/types/known/timestamppb"

	"vrooli-bridge/agent/internal/service"
)

// maxBinary bounds what one command can put on the disk.
const maxBinary = 256 << 20

// Read returns the next part of the program a command named, and nothing at
// its end.
type Read func(ctx context.Context, operation string, offset int64) ([]byte, error)

// Host runs listed programs under one user.
type Host struct {
	Home string
	// ReadingsOnly refuses every install while it says yes: the person let this
	// computer send readings and nothing more. It is asked each time, because a
	// person can allow more later. Nil never refuses.
	ReadingsOnly func() bool
	Services     service.Manager
	Read         Read
	// StoreStatus prints `vrooli credentials store status --format json`.
	StoreStatus func(context.Context) ([]byte, error)

	mu sync.Mutex
}

const (
	ready    = companionv1.CompanionState_COMPANION_STATE_READY
	absent   = companionv1.CompanionState_COMPANION_STATE_ABSENT
	degraded = companionv1.CompanionState_COMPANION_STATE_DEGRADED
	failed   = companionv1.CompanionState_COMPANION_STATE_FAILED
)

// Handle does what one signed command asks and says what is true afterwards.
func (h *Host) Handle(ctx context.Context, command *companionv1.CompanionCommand) *companionv1.CompanionResponse {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := &companionv1.CompanionResponse{OperationId: command.GetOperationId(), NodeId: command.GetNodeId(), ServiceId: command.GetServiceId(), ObservedAt: timestamppb.Now()}
	row, ok := managedservice.Get(command.GetServiceId())
	if !ok || row.ID == managedservice.Desktop || command.GetServiceId() == "" {
		return fail(out, "unknown_service", "update_the_agent")
	}
	definition, err := h.definition(row)
	if err != nil {
		return fail(out, "account_unknown", err.Error())
	}
	switch command.GetKind() {
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL, companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE:
		if h.ReadingsOnly != nil && h.ReadingsOnly() {
			return fail(out, string(managedservice.NeedsFullAccess), "allow_running_work_on_this_computer")
		}
		if row.Unattended {
			if err := h.Services.StartAtBoot(ctx, definition, h.receipt()); err != nil {
				return fail(out, string(managedservice.StartsAfterSignIn), err.Error())
			}
		}
		if err := h.place(ctx, command, definition.ExecPath); err != nil {
			return fail(out, "program_not_placed", err.Error())
		}
		if err := os.MkdirAll(row.Data(h.Home), 0o700); err != nil {
			return fail(out, "folder_not_made", err.Error())
		}
		if _, err := h.Services.Install(ctx, definition); err != nil {
			return fail(out, "service_not_started", err.Error())
		}
		_ = os.Remove(definition.ExecPath + ".old")
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT:
	case companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE, companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE:
		if _, err := h.Services.Uninstall(ctx, definition); err != nil {
			return fail(out, "service_not_removed", err.Error())
		}
		if status, err := h.Services.Status(ctx, definition); err != nil || status.Running {
			return fail(out, "service_still_running", "try_again")
		}
		out.State = companionv1.CompanionState_COMPANION_STATE_REVOKED
		if command.GetKind() == companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE {
			return out
		}
		for _, path := range []string{definition.ExecPath, definition.ExecPath + ".old", row.Data(h.Home)} {
			if err := os.RemoveAll(path); err != nil {
				return fail(out, "files_not_removed", err.Error())
			}
		}
		h.settle(ctx)
		out.State = companionv1.CompanionState_COMPANION_STATE_REMOVED
		return out
	default:
		return fail(out, "unknown_step", "update_the_agent")
	}
	return h.observe(ctx, out, definition)
}

func fail(out *companionv1.CompanionResponse, reason, recovery string) *companionv1.CompanionResponse {
	out.State, out.ReasonCode, out.Recovery = failed, reason, recovery
	return out
}

func (h *Host) observe(ctx context.Context, out *companionv1.CompanionResponse, d service.Definition) *companionv1.CompanionResponse {
	digest, err := fileSum(d.ExecPath)
	if errors.Is(err, os.ErrNotExist) {
		out.State, out.ReasonCode = absent, "not_installed"
		return out
	}
	if err != nil {
		return fail(out, "program_unreadable", err.Error())
	}
	// The version is what is really on the disk, not what was asked for.
	out.Version = digest
	status, err := h.Services.Status(ctx, d)
	switch {
	case err != nil:
		return fail(out, "service_unreadable", err.Error())
	case !status.Installed:
		out.State, out.ReasonCode = absent, "not_installed"
	case !status.Running:
		out.State, out.ReasonCode, out.Recovery = degraded, "not_running", status.Detail
	default:
		out.State, out.ReasonCode = ready, "running"
	}
	return out
}

func (h *Host) definition(row managedservice.Service) (service.Definition, error) {
	if !filepath.IsAbs(h.Home) || row.StateDir == "" {
		return service.Definition{}, errors.New("the home folder is unknown")
	}
	d := service.Definition{Name: row.Binary, Description: row.Description, ExecPath: row.Path(runtime.GOOS, h.Home), Args: []string{"--data", row.Data(h.Home)}}
	if runtime.GOOS == "windows" {
		account, err := user.Current()
		if err != nil {
			return d, err
		}
		d.User = account.Username
		return d, nil
	}
	d.StandardErrorPath = filepath.Join(row.Data(h.Home), "watcher.log")
	return d, nil
}

// place puts exactly the named program at path, or leaves the old one there.
func (h *Host) place(ctx context.Context, command *companionv1.CompanionCommand, path string) error {
	want, size := strings.ToLower(command.GetBinarySha256()), command.GetBinaryBytes()
	if len(want) != 64 || size <= 0 || size > maxBinary {
		return errors.New("the command does not name a program")
	}
	if have, err := fileSum(path); err == nil && have == want {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	next, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	defer next.Close()
	digest := sha256.New()
	for at := int64(0); at < size; {
		part, err := h.Read(ctx, command.GetOperationId(), at)
		if err != nil {
			return fmt.Errorf("read the program: %w", err)
		}
		if len(part) == 0 || at+int64(len(part)) > size {
			return errors.New("the program has another size than announced")
		}
		if _, err := io.MultiWriter(next, digest).Write(part); err != nil {
			return err
		}
		at += int64(len(part))
	}
	if hex.EncodeToString(digest.Sum(nil)) != want {
		return errors.New("the program is not the one that was announced")
	}
	if err := errors.Join(next.Chmod(0o700), next.Sync(), next.Close()); err != nil {
		return err
	}
	// Windows can't replace a running program, but it can rename one.
	if runtime.GOOS == "windows" {
		_ = os.Remove(path + ".old")
		if err := os.Rename(path, path+".old"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	err = os.Rename(next.Name(), path)
	if err != nil && runtime.GOOS == "windows" {
		return errors.Join(err, os.Rename(path+".old", path))
	}
	return err
}

func fileSum(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	file, err := os.Open(path) // #nosec G304 -- a path from the compiled catalogue.
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// Client reaches a running program on its owner-only socket.
func Client(row managedservice.Service) (*http.Client, string) {
	return &http.Client{
		Transport:     localhttp.NewTransport(row.Socket, false),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, localhttp.BaseURL
}

// receipt is where this agent notes that it made this user's services start
// without a login.
func (h *Host) receipt() string {
	return filepath.Join(nodestate.RuntimeDir(h.Home), "state", "bridge-start-without-sign-in")
}

// settle puts that setting back once no program here needs it. With nobody
// signed in that would end this agent too, so it waits for the next time.
func (h *Host) settle(ctx context.Context) {
	if _, err := os.Lstat(h.receipt()); err != nil {
		return
	}
	for _, row := range managedservice.All() {
		if _, err := os.Lstat(row.Path(runtime.GOOS, h.Home)); row.Unattended && !errors.Is(err, os.ErrNotExist) {
			return
		}
	}
	if err := h.Services.UndoStartAtBoot(ctx, h.receipt()); err != nil && !errors.Is(err, service.ErrNobodySignedIn) {
		log.Printf("managed: services still start without a login: %v", err)
	}
}

// Observations says for each listed program whether this computer could host
// it, so nobody has to install one to find out.
func (h *Host) Observations(now time.Time) []capabilityprobe.Observation {
	if h.mu.TryLock() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		h.settle(ctx)
		cancel()
		h.mu.Unlock()
	}
	var out []capabilityprobe.Observation
	for _, row := range managedservice.All() {
		if row.ID == managedservice.Desktop {
			continue
		}
		one := capabilityprobe.Observation{Capability: managedservice.CapabilityID, ID: row.ID, Label: row.Label, State: capabilityprobe.Ready, ProbedAt: now.UTC()}
		refusal := managedservice.Refusal("")
		if h.ReadingsOnly != nil && h.ReadingsOnly() {
			refusal = managedservice.NeedsFullAccess
		} else if row.Unattended {
			refusal, one.Detail = h.unattended(row)
		}
		if refusal != "" {
			one.State, one.Detail = capabilityprobe.Missing, string(refusal)
		}
		out = append(out, one)
	}
	return out
}

// unattended says why the program couldn't work after a restart with nobody
// there, or what choosing this computer would change about it.
func (h *Host) unattended(row managedservice.Service) (refusal managedservice.Refusal, change string) {
	if refusal := h.store(); refusal != "" {
		return refusal, ""
	}
	definition, err := h.definition(row)
	if err != nil {
		return managedservice.StartsAfterSignIn, ""
	}
	switch h.Services.BootStart(definition) {
	case service.BootStartOn:
		return "", ""
	case service.BootStartOff:
		return "", managedservice.WillStartWithoutSignIn
	}
	return managedservice.StartsAfterSignIn, ""
}

// store says whether the credential store opens after a restart with nobody
// there. A Mac's Keychain does not: it waits for a login, and the program is
// not the app that saved the key.
func (h *Host) store() managedservice.Refusal {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	raw, err := h.StoreStatus(ctx)
	var status struct {
		Initialized *bool `json:"initialized"`
		Unattended  *struct {
			Enabled  bool   `json:"enabled"`
			KeyStore string `json:"key_store"`
		} `json:"unattended"`
	}
	start, end := bytes.IndexByte(raw, '{'), bytes.LastIndexByte(raw, '}')
	if start < 0 || end < start || json.Unmarshal(raw[start:end+1], &status) != nil || status.Initialized == nil {
		_ = err
		return managedservice.StoreUnknown
	}
	if !*status.Initialized || status.Unattended == nil || !status.Unattended.Enabled || status.Unattended.KeyStore == "keychain" {
		return managedservice.StoreNeedsAPerson
	}
	return ""
}
