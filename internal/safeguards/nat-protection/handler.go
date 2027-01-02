package natprotection

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// redirectRe matches only the complete simple TCP rule whose deletion argv
// this handler can reproduce exactly:
//
//	-A OUTPUT -p tcp -m tcp --dport 443 -j REDIRECT --to-ports 8085
var redirectRe = regexp.MustCompile(`^-A OUTPUT -p tcp(?: -m tcp)? --dport (\d+) -j REDIRECT --to-ports (\d+)$`)

type handler struct {
	manifest hostreqkit.SafeguardManifest
}

func NewHandler(manifest hostreqkit.SafeguardManifest) hostreqkit.Handler {
	return handler{manifest: manifest}
}

// ApplyForSetupPrivilegeWorker runs this safeguard's existing owner logic as
// root in the bounded setup worker. The worker accepts no caller-selected
// command, rule, or path.
func ApplyForSetupPrivilegeWorker(ctx context.Context, host hostreqkit.Host) error {
	h := handler{manifest: hostreqkit.SafeguardManifest{Name: "nat_protection", Handler: "nat_protection"}}
	status, err := h.Apply(host, hostreqkit.ItemStatus{SupportClass: hostreqkit.SupportSupported}, hostreqkit.EnsureOptions{
		Context:  ctx,
		SudoMode: "skip",
	})
	if err != nil {
		return err
	}
	if status.Applied {
		return nil
	}
	if len(status.Notes) == 0 {
		return errors.New("NAT protection worker did not verify rule removal")
	}
	return errors.New(strings.Join(status.Notes, "; "))
}

func (h handler) Name() string           { return h.manifest.Name }
func (h handler) Kind() hostreqspec.Kind { return hostreqspec.KindSafeguard }

func (h handler) Inspect(host hostreqkit.Host, requirement hostreqspec.ResolvedRequirement) hostreqkit.ItemStatus {
	status := hostreqkit.BaseStatus(requirement)
	status.SupportClass = hostreqkit.SupportSupported

	if requirement.Manual {
		status.SupportClass = hostreqkit.SupportManualOnly
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		return status
	}

	if host.OS != string(hostreqspec.PlatformLinux) {
		status.SupportClass = hostreqkit.SupportUnsupported
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		status.Notes = append(status.Notes, "NAT protection is only supported on Linux")
		return status
	}

	if _, err := hostreqkit.LookPathFn("iptables"); err != nil {
		status.SupportClass = hostreqkit.SupportNotApplicable
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		status.Notes = append(status.Notes, "iptables not available; NAT protection not applicable")
		return status
	}

	dead, err := findDeadRedirects()
	if err != nil {
		status.Notes = append(status.Notes, "could not inspect NAT redirect rules: "+err.Error())
		return status
	}
	if len(dead) == 0 {
		status.Applied = true
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		status.Notes = append(status.Notes, "no dead NAT redirect rules found")
		return status
	}

	for _, r := range dead {
		status.Notes = append(status.Notes,
			fmt.Sprintf("dead redirect: port %s -> %s (nothing listening on %s)", r.srcPort, r.dstPort, r.dstPort))
	}
	return status
}

func (h handler) Apply(host hostreqkit.Host, status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions) (hostreqkit.ItemStatus, error) {
	switch status.SupportClass {
	case hostreqkit.SupportUnsupported:
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		return status, nil
	case hostreqkit.SupportNotApplicable:
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		return status, nil
	case hostreqkit.SupportManualOnly:
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		status.Notes = append(status.Notes, "manual safeguard action required by manifest declaration")
		return status, nil
	}

	if status.Applied {
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		return status, nil
	}

	if opts.DryRun {
		status.ExecutionState = hostreqkit.ExecutionWouldApply
		status.Notes = append(status.Notes, "dry-run: would remove dead NAT redirect rules")
		return status, nil
	}
	if session, ok := opts.SetupPrivilegeSession.(hostreqkit.NATProtectionSetupPrivilegeSession); ok {
		if err := session.ApplyNATProtection(opts.Context); err != nil {
			return hostreqkit.FailureStatus(status, err), nil
		}
		status.Applied = true
		status.ExecutionState = hostreqkit.ExecutionApplied
		status.Notes = append(status.Notes, "dead NAT redirect rules removed and verified by the setup privilege worker")
		return status, nil
	}

	dead, err := findDeadRedirectsContext(opts.Context)
	if err != nil {
		return hostreqkit.FailureStatus(status, fmt.Errorf("inspect NAT redirect rules: %w", err)), nil
	}
	if len(dead) == 0 {
		status.Applied = true
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		status.Notes = append(status.Notes, "no dead NAT redirect rules to remove")
		return status, nil
	}

	removed := 0
	for _, r := range dead {
		if err := hostreqkit.RunPrivilegedCommand(opts.SudoMode, "iptables",
			[]string{"-t", "nat", "-D", "OUTPUT", "-p", "tcp", "--dport", r.srcPort, "-j", "REDIRECT", "--to-ports", r.dstPort},
			opts,
		); err != nil {
			status.Notes = append(status.Notes,
				fmt.Sprintf("failed to remove redirect %s->%s: %s", r.srcPort, r.dstPort, err))
			continue
		}
		removed++
		status.Notes = append(status.Notes,
			fmt.Sprintf("removed dead redirect: port %s -> %s", r.srcPort, r.dstPort))
	}

	// Verify no dead redirects remain.
	remaining, err := findDeadRedirectsContext(opts.Context)
	if err != nil {
		return hostreqkit.FailureStatus(status, fmt.Errorf("verify NAT redirect removal: %w", err)), nil
	}
	if len(remaining) == 0 {
		status.Applied = true
		status.ExecutionState = hostreqkit.ExecutionApplied
		status.Notes = append(status.Notes, fmt.Sprintf("removed %d dead NAT redirect rules", removed))
		return status, nil
	}

	status.ExecutionState = hostreqkit.ExecutionFailed
	status.Notes = append(status.Notes,
		fmt.Sprintf("removed %d rules but %d dead redirects remain", removed, len(remaining)))
	return status, nil
}

type redirect struct {
	srcPort string
	dstPort string
}

func findDeadRedirects() ([]redirect, error) {
	return findDeadRedirectsWith(hostreqkit.CombinedOutputFn)
}

func findDeadRedirectsContext(ctx context.Context) ([]redirect, error) {
	if ctx == nil {
		return findDeadRedirects()
	}
	return findDeadRedirectsWith(func(name string, args ...string) ([]byte, error) {
		return hostreqkit.CombinedOutputContextFn(ctx, name, args...)
	})
}

func findDeadRedirectsWith(run func(string, ...string) ([]byte, error)) ([]redirect, error) {
	out, err := run("iptables", "-t", "nat", "-S", "OUTPUT")
	if err != nil {
		return nil, fmt.Errorf("list NAT OUTPUT rules: %w", err)
	}

	ssOut, ssErr := run("ss", "-tln")
	if ssErr != nil {
		return nil, fmt.Errorf("list listening TCP ports: %w", ssErr)
	}
	ssLines := string(ssOut)

	var dead []redirect
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, "REDIRECT") {
			continue
		}
		protocol := ruleProtocol(line)
		if protocol != "tcp" {
			if protocol == "" {
				return nil, fmt.Errorf("cannot safely determine the protocol for a NAT REDIRECT rule")
			}
			continue
		}
		m := redirectRe.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("unsupported TCP NAT REDIRECT rule; refusing to remove a partial match")
		}
		srcPort, dstPort := m[1], m[2]
		if !portListening(ssLines, dstPort) {
			dead = append(dead, redirect{srcPort: srcPort, dstPort: dstPort})
		}
	}

	// Sort by source port descending so removal by exact match works cleanly.
	sort.Slice(dead, func(i, j int) bool {
		pi, _ := strconv.Atoi(dead[i].srcPort)
		pj, _ := strconv.Atoi(dead[j].srcPort)
		return pi > pj
	})
	return dead, nil
}

func ruleProtocol(line string) string {
	fields := strings.Fields(line)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "-p" || fields[i] == "--protocol" {
			if fields[i+1] != "!" {
				return fields[i+1]
			}
			if i+2 < len(fields) {
				return "!" + fields[i+2]
			}
		}
	}
	return ""
}

// portListening checks whether any line in ss -tln output shows a listener
// on the given port. It avoids false positives from partial matches (e.g.
// port 80 matching port 8080) by requiring a non-digit after the port number.
func portListening(ssOutput, port string) bool {
	marker := ":" + port
	for _, line := range strings.Split(ssOutput, "\n") {
		idx := strings.Index(line, marker)
		if idx < 0 {
			continue
		}
		after := idx + len(marker)
		if after >= len(line) || !isDigit(line[after]) {
			return true
		}
	}
	return false
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}
