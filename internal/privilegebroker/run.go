package privilegebroker

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os/signal"
	"time"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/hostreboot"
)

const (
	runParameterA            = 2
	rebootPrepareLeadDefault = 10 * time.Minute
)

// RunServiceCommand is intentionally an internal entry point invoked only by
// the root-owned systemd unit. It exposes no user-facing generic command.
func RunServiceCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "serve" {
		fmt.Fprintln(stderr, "privilege broker requires the serve command")
		return runParameterA
	}
	flags := flag.NewFlagSet("privilege-broker serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	socket := flags.String("socket", SocketPath(), "")
	allowedUID := flags.Uint("allowed-uid", 0, "")
	socketGID := flags.Int("socket-gid", -1, "")
	auditPath := flags.String("audit-path", defaultAuditPath, "")
	runtimeHomeRoot := flags.String("runtime-home-root", "", "")
	rebootPrepareLead := flags.Duration("reboot-prepare-lead", rebootPrepareLeadDefault, "host reboot preparation lead")
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *allowedUID > uint(^uint32(0)) {
		if err == nil {
			fmt.Fprintln(stderr, "valid --allowed-uid is required")
		}
		return runParameterA
	}
	if *rebootPrepareLead < time.Minute || *rebootPrepareLead > 30*time.Minute {
		fmt.Fprintln(stderr, "host reboot preparation lead must be between 1 and 30 minutes")
		return runParameterA
	}
	runtimeRepair := executeRuntimeHomeRepair
	if *runtimeHomeRoot != "" {
		fixedRoot := *runtimeHomeRoot
		runtimeRepair = func(ctx context.Context, subject RuntimeHomeSubject) Result {
			return executeRuntimeHomeRepairAt(ctx, subject, fixedRoot)
		}
	}
	admission, admissionErr := installedLocalAdmission(uint32(*allowedUID), OSExecutor{})
	if admissionErr != nil {
		fmt.Fprintln(stderr, "local-service admission unavailable:", admissionErr)
	}
	// The installed executable serves from a root-owned directory outside
	// the checkout. Reboot participants must use the build's pinned layout.
	var reboot *hostreboot.Coordinator
	rebootErr := buildinfo.PinCompiledRuntimeHome()
	if rebootErr == nil {
		reboot, rebootErr = installedHostReboot(OSExecutor{}, uint32(*allowedUID))
	}
	if rebootErr != nil {
		fmt.Fprintln(stderr, "host reboot coordinator unavailable:", rebootErr)
	}
	b, err := New(Config{HostReboot: reboot, RebootPrepareLead: *rebootPrepareLead, SocketPath: *socket, AllowedUID: uint32(*allowedUID), SocketGID: *socketGID, AuditPath: *auditPath, RuntimeHomeRepair: runtimeRepair, LocalAdmission: admission})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), serviceSignals()...)
	defer stop()
	if admission != nil {
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				operation, cancel := context.WithTimeout(ctx, 20*time.Second)
				results := admission.Reconcile(operation)
				cancel()
				for _, result := range results {
					if result.Changed || result.Status == "failed" {
						request := Request{RequestID: "local-converge-" + time.Now().UTC().Format("20060102T150405.000000000"), Action: result.Action}
						if result.LocalAdmission != nil {
							request.LocalAdmission = &LocalAdmissionSubject{Binding: result.LocalAdmission.Binding}
						}
						b.audit(uint32(*allowedUID), request, result)
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	if reboot != nil {
		go func() {
			ticker := time.NewTicker(rebootPollInterval)
			defer ticker.Stop()
			var previousError string
			for {
				operation, cancel := context.WithTimeout(ctx, *rebootPrepareLead+2*time.Minute)
				err := reboot.Reconcile(operation, time.Now())
				cancel()
				if err != nil && err.Error() != previousError {
					fmt.Fprintln(stderr, "host reboot reconciliation:", err)
					previousError = err.Error()
				} else if err == nil {
					previousError = ""
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	if err := b.Serve(ctx); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
