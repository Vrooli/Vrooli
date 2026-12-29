package cliinstall

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/internal/buildadmission"
	publiccapacity "github.com/vrooli/vrooli/packages/capacity"
)

// cliBuildMemoryReservation is the existing declared Go-module builder
// estimate. It is provisional for CLI compilation until an owner measures it.
const (
	cliBuildMemoryReservation = int64(394 << 20)
	cliBuildCleanupTimeout    = 5 * time.Second
)

const (
	cliBuildStopGrace         = 2 * time.Second
	cliBuildGroupPollInterval = 25 * time.Millisecond
)

var errCLIProcessGroupCleanupUnverified = errors.New("CLI build process-group cleanup is unverified")

type cliAdmissionBroker interface {
	Admit(context.Context, publiccapacity.Work) (publiccapacity.RenewableLease, publiccapacity.Verdict, error)
	Close() error
}

var (
	openCLIBuildBroker = func(ctx context.Context) (cliAdmissionBroker, error) {
		return publiccapacity.NewBroker(ctx, "")
	}
	// maintainCLIBuild renews the build's lease; tests shorten its cadence.
	maintainCLIBuild = publiccapacity.Maintain
)

func withCLIInstallAdmission(ctx context.Context, name string, work func(context.Context) error) (resultErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(name) == "" || work == nil {
		return fmt.Errorf("CLI build admission requires an installable name and work")
	}
	// A terminated command (a caller's timeout, a service stop, a closed
	// terminal) must still stop its build and release its claim. Without this
	// SIGTERM and SIGHUP end the process through Go's default handler, which
	// runs no cleanup: the claim then charges the ledger until it expires and
	// the detached build keeps compiling unaccounted. SIGKILL cannot be handled;
	// the ledger reaps those claims once their holder process is gone.
	ctx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stopSignals()
	broker, err := openCLIBuildBroker(ctx)
	if err != nil {
		return fmt.Errorf("CLI build admission unavailable: open capacity broker: %w", err)
	}
	defer func() {
		if closeErr := broker.Close(); closeErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("close CLI build capacity broker: %w", closeErr))
		}
	}()

	ownerID, err := cliBuildOwnerID(name)
	if err != nil {
		return err
	}
	lease, verdict, err := broker.Admit(ctx, publiccapacity.Work{OwnerID: ownerID, Demand: publiccapacity.Demand{RAMBytes: cliBuildMemoryReservation}})
	if err != nil {
		return fmt.Errorf("CLI build admission failed: %w", err)
	}
	if lease == nil {
		return buildadmission.Refused(slog.Default(), "command "+name, verdict)
	}

	scope := maintainCLIBuild(ctx, lease)
	resultErr = errors.Join(work(scope.Context()), ctx.Err())
	scope.StopRenew()
	resultErr = errors.Join(resultErr, scope.Lost())
	if errors.Is(resultErr, errCLIProcessGroupCleanupUnverified) {
		return errors.Join(resultErr, errors.New("capacity lease was retained because build descendants may still be active"))
	}
	if releaseErr := scope.Release(context.WithoutCancel(ctx)); releaseErr != nil {
		resultErr = errors.Join(resultErr, fmt.Errorf("release CLI build capacity lease: %w", releaseErr))
	}
	return resultErr
}

func cliBuildOwnerID(name string) (string, error) {
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("create CLI build owner identity: %w", err)
	}
	name = strings.NewReplacer(":", "-", "/", "-", "\\", "-").Replace(strings.TrimSpace(name))
	// The broker records this process as the claim's holder, so the ledger
	// releases the claim itself if this process is killed before it can.
	ownerID := publiccapacity.OwnerIDFor("cli-install", name, hex.EncodeToString(nonce[:]))
	if ownerID == "" {
		return "", fmt.Errorf("invalid CLI build owner identity")
	}
	return ownerID, nil
}
